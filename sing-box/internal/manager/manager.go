package manager

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

type CoreManager struct {
	opMu         sync.Mutex
	mu           sync.Mutex
	coreType     string
	binary       string
	dataDir      string
	configFile   string
	cmd          *exec.Cmd
	cmdDone      chan struct{}
	startedAt    time.Time
	crashStreak  int
	nextRetryAt  time.Time
	lastHashJSON string
}

func New(coreType, binary, dataDir, configFile string) *CoreManager {
	_ = os.MkdirAll(dataDir, 0o755)
	return &CoreManager{
		coreType:   coreType,
		binary:     binary,
		dataDir:    dataDir,
		configFile: configFile,
	}
}

func (m *CoreManager) Status() (bool, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cmd == nil || m.cmd.Process == nil {
		return false, 0
	}
	if m.cmd.ProcessState != nil {
		return false, 0
	}
	return true, m.cmd.Process.Pid
}

func (m *CoreManager) TestConfigSyntax(cfg map[string]any) bool {
	f, err := os.CreateTemp(m.dataDir, m.coreType+".preflight-*.json")
	if err != nil {
		fmt.Printf("[%s] 创建预检临时配置失败: %v\n", m.coreType, err)
		return false
	}
	tmp := f.Name()
	_ = f.Close()
	defer os.Remove(tmp)

	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		fmt.Printf("[%s] 序列化预检配置失败: %v\n", m.coreType, err)
		return false
	}
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		fmt.Printf("[%s] 写入预检配置失败: %v\n", m.coreType, err)
		return false
	}

	var args []string
	if m.coreType == "singbox" {
		args = []string{"check", "-c", tmp}
	} else {
		args = []string{"run", "-test", "-config", tmp}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, m.binary, args...).CombinedOutput()
	if err == nil {
		return true
	}
	if m.coreType == "xray" {
		ctxAlt, cancelAlt := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancelAlt()
		outAlt, errAlt := exec.CommandContext(ctxAlt, m.binary, "-test", "-config", tmp).CombinedOutput()
		if errAlt == nil {
			return true
		}
		fmt.Printf("[xray] 语法校验失败: %s\n", strings.TrimSpace(string(outAlt)))
		return false
	}
	fmt.Printf("[%s] 语法校验失败: %s\n", m.coreType, strings.TrimSpace(string(out)))
	return false
}

func (m *CoreManager) ApplyConfig(cfg map[string]any) bool {
	if !m.TestConfigSyntax(cfg) {
		fmt.Printf("[%s] 配置未通过语法校验，保持原有配置，拒绝加载！\n", m.coreType)
		return false
	}
	canonical, err := json.Marshal(cfg)
	if err != nil {
		return false
	}

	m.mu.Lock()
	oldCanonical := m.lastHashJSON
	if oldCanonical == "" {
		if raw, rerr := os.ReadFile(m.configFile); rerr == nil {
			var doc any
			if json.Unmarshal(raw, &doc) == nil {
				if b, berr := json.Marshal(doc); berr == nil {
					oldCanonical = string(b)
				}
			}
		}
	}
	if bytes.Equal(canonical, []byte(oldCanonical)) {
		m.lastHashJSON = oldCanonical
		m.mu.Unlock()
		return false
	}

	pretty, _ := json.MarshalIndent(cfg, "", "  ")
	tmpWrite := m.configFile + ".tmp"
	if err := os.WriteFile(tmpWrite, pretty, 0o600); err != nil {
		m.mu.Unlock()
		fmt.Printf("[%s] 写入临时配置失败: %v\n", m.coreType, err)
		return false
	}
	if err := os.Rename(tmpWrite, m.configFile); err != nil {
		_ = os.Remove(tmpWrite)
		m.mu.Unlock()
		fmt.Printf("[%s] 原子替换配置失败: %v\n", m.coreType, err)
		return false
	}
	m.lastHashJSON = string(canonical)
	running := m.cmd != nil && m.cmd.Process != nil && m.cmd.ProcessState == nil
	m.mu.Unlock()

	if running {
		fmt.Printf("[%s] ✅ 配置文件更新存盘，平滑重启核心中...\n", m.coreType)
		m.Restart()
	} else {
		fmt.Printf("[%s] ✅ 配置文件已校验存盘。\n", m.coreType)
	}
	return true
}

func (m *CoreManager) startLocked() {
	m.mu.Lock()
	if m.cmd != nil && m.cmd.Process != nil && m.cmd.ProcessState == nil {
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()

	if _, err := os.Stat(m.configFile); err != nil {
		fmt.Printf("[%s] 警告: 配置文件不存在，无法启动\n", m.coreType)
		return
	}
	var args []string
	if m.coreType == "singbox" {
		args = []string{"run", "-c", m.configFile}
	} else {
		args = []string{"run", "-config", m.configFile}
	}
	cmd := exec.Command(m.binary, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		fmt.Printf("[%s] 核心启动失败: %v\n", m.coreType, err)
		return
	}
	done := make(chan struct{})
	m.mu.Lock()
	m.cmd = cmd
	m.cmdDone = done
	m.startedAt = time.Now()
	m.mu.Unlock()
	fmt.Printf("[%s] 核心已启动，PID: %d\n", m.coreType, cmd.Process.Pid)

	go func(c *exec.Cmd, ch chan struct{}) {
		_ = c.Wait()
		m.mu.Lock()
		if m.cmd == c {
			m.cmd = nil
			m.cmdDone = nil
		}
		m.mu.Unlock()
		close(ch)
	}(cmd, done)
}

func (m *CoreManager) stopLocked() {
	m.mu.Lock()
	cmd := m.cmd
	done := m.cmdDone
	m.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	if done != nil {
		select {
		case <-done:
			return
		case <-time.After(5 * time.Second):
		}
	} else {
		time.Sleep(300 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	if done != nil {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	} else {
		time.Sleep(200 * time.Millisecond)
	}
	m.mu.Lock()
	if m.cmd == cmd {
		m.cmd = nil
		m.cmdDone = nil
	}
	m.mu.Unlock()
}

func (m *CoreManager) Start() {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.crashStreak = 0
	m.nextRetryAt = time.Time{}
	m.startLocked()
}

func (m *CoreManager) Stop() {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.stopLocked()
}

func (m *CoreManager) Restart() {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.stopLocked()
	m.crashStreak = 0
	m.nextRetryAt = time.Time{}
	m.startLocked()
}

func (m *CoreManager) PollWatchdog() {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	alive, _ := m.Status()
	if alive {
		m.mu.Lock()
		uptime := time.Since(m.startedAt)
		m.mu.Unlock()
		if uptime >= 30*time.Second && m.crashStreak > 0 {
			m.crashStreak = 0
			m.nextRetryAt = time.Time{}
		}
		return
	}

	now := time.Now()
	if !m.nextRetryAt.IsZero() && now.Before(m.nextRetryAt) {
		return
	}

	m.crashStreak++
	backoff := 2 * time.Second
	switch {
	case m.crashStreak >= 4:
		backoff = 30 * time.Second
	case m.crashStreak == 3:
		backoff = 10 * time.Second
	case m.crashStreak == 2:
		backoff = 5 * time.Second
	}
	m.nextRetryAt = now.Add(backoff)
	fmt.Printf("[Watchdog] 发现 %s 核心脱机，看门狗拉起恢复 (第 %d 次重试)...\n", m.coreType, m.crashStreak)
	m.startLocked()
}
