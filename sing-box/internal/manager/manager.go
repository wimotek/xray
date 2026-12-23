package manager

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

type CoreManager struct {
	mu           sync.Mutex
	coreType     string
	binary       string
	dataDir      string
	configFile   string
	cmd          *exec.Cmd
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
	tmp := filepath.Join(m.dataDir, m.coreType+".preflight.json")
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
	out, err := exec.Command(m.binary, args...).CombinedOutput()
	if err == nil {
		return true
	}
	if m.coreType == "xray" {
		outAlt, errAlt := exec.Command(m.binary, "-test", "-config", tmp).CombinedOutput()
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

func (m *CoreManager) Start() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cmd != nil && m.cmd.Process != nil && m.cmd.ProcessState == nil {
		return
	}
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
	m.cmd = cmd
	fmt.Printf("[%s] 核心已启动，PID: %d\n", m.coreType, cmd.Process.Pid)
	go func(c *exec.Cmd) {
		_ = c.Wait()
		m.mu.Lock()
		if m.cmd == c {
			m.cmd = nil
		}
		m.mu.Unlock()
	}(cmd)
}

func (m *CoreManager) Stop() {
	m.mu.Lock()
	cmd := m.cmd
	m.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		m.mu.Lock()
		alive := m.cmd == cmd
		m.mu.Unlock()
		if !alive {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	time.Sleep(200 * time.Millisecond)
	m.mu.Lock()
	if m.cmd == cmd {
		m.cmd = nil
	}
	m.mu.Unlock()
}

func (m *CoreManager) Restart() {
	m.Stop()
	m.Start()
}

func (m *CoreManager) PollWatchdog() {
	alive, _ := m.Status()
	if !alive {
		fmt.Printf("[Watchdog] 发现 %s 核心脱机，看门狗秒级拉起恢复...\n", m.coreType)
		m.Start()
	}
}
