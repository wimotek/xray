package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
	"wimotek/edge-agent/internal/builder"
	"wimotek/edge-agent/internal/config"
	"wimotek/edge-agent/internal/health"
	"wimotek/edge-agent/internal/hub"
	"wimotek/edge-agent/internal/keys"
	"wimotek/edge-agent/internal/manager"
	"wimotek/edge-agent/internal/netdet"
	"wimotek/edge-agent/internal/stats"
	"wimotek/edge-agent/internal/tunnel"
)

type App struct {
	mu            sync.Mutex
	cfg           *config.Config
	coreMgr       *manager.CoreManager
	hubClient     *hub.Client
	tunnelSup     *tunnel.Supervisor
	nodeID        string
	privKey       string
	pubKey        string
	shortID       string
	netMode       string
	extIPv4       string
	extIPv6       string
	extIP         string
	listenAddr    string
	hy2CertPath   string
	hy2KeyPath    string
	hy2CertSHA256 string
	clients       []builder.UserClient
	hubState      string
	stopCh        chan struct{}
	stopOnce      sync.Once
}

func newApp(cfg *config.Config) *App {
	_ = os.MkdirAll(cfg.DataDir, 0o755)
	nodeID := keys.LoadOrCreateNodeID(cfg.NodeIDFile)
	shortID := keys.LoadOrCreateShortID(cfg.ShortIDFile)
	label := "Xray"
	if cfg.CoreType == "singbox" {
		label = "Sing-box"
	}
	privKey, pubKey, err := keys.LoadOrCreateRealityKeys(cfg.ConfigFile, cfg.PrivateKeyFile, cfg.PublicKeyFile, label)
	if err != nil {
		fmt.Printf("[EdgeAgent] ❌ 初始化 REALITY 密钥失败: %v\n", err)
		os.Exit(1)
	}
	netMode, v4, v6 := netdet.DetectNetworkProfile(cfg.NetMode, cfg.ReverseTunnelEnv)
	primaryIP := v4
	if primaryIP == "" {
		if v6 != "" {
			primaryIP = "[" + v6 + "]"
		} else {
			primaryIP = "127.0.0.1"
		}
	}
	listenAddr := netdet.DetectListenAddress()
	return &App{
		cfg:        cfg,
		coreMgr:    manager.New(cfg.CoreType, cfg.CoreBinary, cfg.DataDir, cfg.ConfigFile),
		hubClient:  hub.NewClient(cfg.PanelURL, nodeID, cfg.NodeKeyFile, cfg.BootstrapToken, cfg.CoreType, cfg.CertPinSHA256),
		nodeID:     nodeID,
		privKey:    privKey,
		pubKey:     pubKey,
		shortID:    shortID,
		netMode:    netMode,
		extIPv4:    v4,
		extIPv6:    v6,
		extIP:      primaryIP,
		listenAddr: listenAddr,
		stopCh:     make(chan struct{}),
	}
}

func (a *App) printBanner() {
	mportDesc := ""
	if a.cfg.Hy2Mport != "" {
		mportDesc = ", mport:" + a.cfg.Hy2Mport
	}
	hy2Desc := "关闭"
	if a.cfg.Hy2Enabled {
		sniDesc := a.cfg.EffectiveHy2SNI()
		if strings.TrimSpace(a.cfg.Hy2SNI) == "" {
			sniDesc += " (自动对齐 REALITY)"
		}
		hy2Desc = fmt.Sprintf("开启 (UDP:%d%s, SNI:%s, insecure=%v)", a.cfg.Hy2Port, mportDesc, sniDesc, a.cfg.Hy2Insecure)
	}
	listenDesc := a.listenAddr + " (仅 IPv4)"
	if a.listenAddr == "::" {
		listenDesc = ":: (IPv4+IPv6 双栈)"
	}
	cnDesc := "允许回国 (默认)"
	if a.cfg.BlockCN {
		cnDesc = "全局禁回国 (geosite:cn / geoip:cn)"
	} else if a.cfg.CNBlockApps != "" || a.cfg.CNBlockDomains != "" {
		cnDesc = fmt.Sprintf("默认允许回国 · 精细禁用应用:[%s] 域名:[%s]", fallbackText(a.cfg.CNBlockApps, "无"), fallbackText(a.cfg.CNBlockDomains, "无"))
	}
	fmt.Println("==================================================================")
	fmt.Printf("   Wimotek Go Edge Agent (Single Binary | core=%s)\n", a.cfg.CoreType)
	fmt.Println("==================================================================")
	fmt.Printf("[*] Node ID      : %s\n", a.nodeID)
	fmt.Printf("[*] External IPv4: %s\n", fallbackText(a.extIPv4, "无 (None)"))
	fmt.Printf("[*] External IPv6: %s\n", fallbackText(a.extIPv6, "无 (None)"))
	fmt.Printf("[*] Primary IP   : %s\n", a.extIP)
	fmt.Printf("[*] Listen Addr  : %s\n", listenDesc)
	fmt.Printf("[*] Initial Mode : %s (策略: %s)\n", strings.ToUpper(a.netMode), strings.ToUpper(a.cfg.NetMode))
	fmt.Printf("[*] Camouflage   : %s (SNI: %s)\n", a.cfg.Dest, a.cfg.ServerNames)
	fmt.Printf("[*] Block CN     : %s\n", cnDesc)
	fmt.Printf("[*] Hysteria2 UDP: %s\n", hy2Desc)
	fmt.Printf("[*] Log Level    : %s\n", a.cfg.LogLevel)
	fmt.Printf("[*] Panel Hub URL: %s\n", fallbackText(a.cfg.PanelURL, "纯单机模式 (Standalone)"))
	fmt.Println("==================================================================")
}

func fallbackText(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func (a *App) ensureHy2Certs() {
	if a.netMode != "direct" || !a.cfg.Hy2Enabled || a.cfg.Hy2Port <= 0 {
		return
	}
	effSNI := a.cfg.EffectiveHy2SNI()
	hasCustomCert := a.cfg.Hy2CertPath != "" && a.cfg.Hy2KeyPath != ""
	certPath, keyPath := a.cfg.EffectiveHy2CertPaths()
	if hasCustomCert {
		if fileExists(certPath) && fileExists(keyPath) && keys.IsCertValid(certPath, keyPath) {
			a.hy2CertPath, a.hy2KeyPath = certPath, keyPath
			a.hy2CertSHA256 = keys.ComputeCertSHA256(certPath)
			return
		}
		fmt.Printf("[%s] ⚠️ 自定义 Hysteria2 证书缺失、损坏或已临期 (%s / %s)，自动回退生成自签证书\n", a.cfg.CoreType, certPath, keyPath)
		certPath, keyPath = a.cfg.AutoHy2CertFile, a.cfg.AutoHy2KeyFile
		a.cfg.Hy2Insecure = true
	}
	if fileExists(certPath) && fileExists(keyPath) && keys.IsCertValidForHost(certPath, keyPath, effSNI) {
		a.hy2CertPath, a.hy2KeyPath = certPath, keyPath
		a.hy2CertSHA256 = keys.ComputeCertSHA256(certPath)
		return
	}
	if err := keys.GenerateSelfSignedCert(effSNI, certPath, keyPath, 3650); err != nil {
		fmt.Printf("[%s] ❌ 生成 Hysteria2 自签证书失败: %v\n", a.cfg.CoreType, err)
		return
	}
	fmt.Printf("[%s] 🔐 已自动生成 Hysteria2 ECDSA TLS 自签证书 (SNI: %s)\n", a.cfg.CoreType, effSNI)
	a.hy2CertPath, a.hy2KeyPath = certPath, keyPath
	a.hy2CertSHA256 = keys.ComputeCertSHA256(certPath)
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func (a *App) buildConfig(isStandalone bool, shortID string) map[string]any {
	a.ensureHy2Certs()
	if shortID == "" {
		shortID = a.shortID
	}
	return builder.BuildConfig(builder.BuildParams{
		CoreType:      a.cfg.CoreType,
		NetMode:       a.netMode,
		Clients:       a.clients,
		PrivateKey:    a.privKey,
		ShortID:       shortID,
		Port:          a.cfg.Port,
		BridgePort:    a.cfg.LocalBridgePort,
		StatsPort:     a.cfg.StatsPort,
		Dest:          a.cfg.Dest,
		ServerNames:   a.cfg.ServerNameList(),
		ListenAddr:    a.listenAddr,
		IsStandalone:  isStandalone,
		BlockCN:        a.cfg.BlockCN,
		CNBlockApps:    a.cfg.CNBlockApps,
		CNBlockDomains: a.cfg.CNBlockDomains,
		RuleSetDir:     a.cfg.RuleSetDir,
		Hy2Enabled:    a.cfg.Hy2Enabled,
		Hy2Port:       a.cfg.Hy2Port,
		Hy2CertPath:   a.hy2CertPath,
		Hy2KeyPath:    a.hy2KeyPath,
		Hy2Masquerade: a.cfg.Hy2Masquerade,
		Hy2UpMbps:     a.cfg.Hy2UpMbps,
		Hy2DownMbps:   a.cfg.Hy2DownMbps,
		LogLevel:      a.cfg.LogLevel,
	})
}

func (a *App) writeStandaloneInfo() {
	firstSNI := a.cfg.FirstServerName()
	uid := a.cfg.StandaloneUUID
	vlessLink := fmt.Sprintf(
		"vless://%s@%s:%d?security=reality&encryption=none&pbk=%s&headerType=none&fp=chrome&type=tcp&flow=xtls-rprx-vision&sni=%s&sid=%s#%s-Reality-Standalone",
		uid, a.extIP, a.cfg.Port, a.pubKey, url.QueryEscape(firstSNI), a.shortID, a.cfg.CoreType,
	)
	hy2Section := ""
	if a.cfg.Hy2Enabled && a.netMode == "direct" && a.cfg.Hy2Port > 0 {
		mportQ := ""
		if a.cfg.Hy2Mport != "" {
			mportQ = "&mport=" + a.cfg.Hy2Mport
		}
		effHy2SNI := a.cfg.EffectiveHy2SNI()
		var hy2Link string
		if a.cfg.Hy2Insecure && len(a.hy2CertSHA256) == 64 {
			hy2Link = fmt.Sprintf(
				"hysteria2://%s@%s:%d?sni=%s%s&pinSHA256=%s&insecure=0#%s-Hy2-Standalone",
				uid, a.extIP, a.cfg.Hy2Port, url.QueryEscape(effHy2SNI), mportQ, a.hy2CertSHA256, a.cfg.CoreType,
			)
		} else {
			ins := 0
			if a.cfg.Hy2Insecure {
				ins = 1
			}
			hy2Link = fmt.Sprintf(
				"hysteria2://%s@%s:%d?sni=%s%s&insecure=%d#%s-Hy2-Standalone",
				uid, a.extIP, a.cfg.Hy2Port, url.QueryEscape(effHy2SNI), mportQ, ins, a.cfg.CoreType,
			)
		}
		hy2Section = fmt.Sprintf("\nHysteria2 导入链接:\n%s\n", hy2Link)
	}
	content := fmt.Sprintf(
		"======================================================\n  %s 单机节点配置信息\n======================================================\n地址: %s\nTCP 端口: %d\nUUID: %s\nSNI: %s\nPublicKey: %s\nShortId: %s\n\nVLESS-REALITY 导入链接:\n%s\n%s======================================================\n",
		strings.ToUpper(a.cfg.CoreType), a.extIP, a.cfg.Port, uid, firstSNI, a.pubKey, a.shortID, vlessLink, hy2Section,
	)
	_ = os.WriteFile(a.cfg.ClientInfoFile, []byte(content), 0o600)
	fmt.Print(content)
}

func (a *App) evaluateHealth() health.Status {
	alive, pid := a.coreMgr.Status()
	a.mu.Lock()
	mode := a.netMode
	ts := a.tunnelSup
	a.mu.Unlock()
	tActive := ts != nil && ts.IsRunning()
	tConn := ts != nil && ts.IsConnected()
	return health.Evaluate(
		a.cfg.CoreType, alive, pid, mode,
		a.cfg.Port, a.cfg.LocalBridgePort, a.cfg.StatsPort,
		a.cfg.PanelURL == "",
		a.cfg.Hy2Enabled, a.cfg.Hy2Port,
		tActive, tConn,
	)
}

func (a *App) ensureTunnel() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.netMode == "reverse_wss" && a.hubClient.NodeKey != "" && a.tunnelSup == nil {
		sup := tunnel.NewSupervisor(a.cfg.PanelURL, a.nodeID, a.hubClient.NodeKey, a.cfg.LocalBridgePort, a.cfg.CertPinSHA256)
		sup.Start()
		a.tunnelSup = sup
	}
}

func (a *App) stopTunnel() {
	a.mu.Lock()
	sup := a.tunnelSup
	a.tunnelSup = nil
	a.mu.Unlock()
	if sup != nil {
		sup.Stop()
	}
}

func (a *App) syncLoop() {
	for {
		sleepDur := 60 * time.Second
		localHealth := a.evaluateHealth()
		hbResp, ok := a.hubClient.SendHeartbeat(hub.HeartbeatParams{
			NetMode:       a.netMode,
			PreferredMode: a.cfg.NetMode,
			IP:            a.extIP,
			IPv4:          a.extIPv4,
			IPv6:          a.extIPv6,
			Port:          a.cfg.Port,
			Dest:          a.cfg.Dest,
			SNI:           a.cfg.FirstServerName(),
			ServerNames:   a.cfg.ServerNames,
			PBK:           a.pubKey,
			SID:           a.shortID,
			BlockCN:        a.cfg.BlockCN,
			CNBlockApps:    a.cfg.CNBlockApps,
			CNBlockDomains: a.cfg.CNBlockDomains,
			Hy2Enabled:     a.cfg.Hy2Enabled,
			Hy2Port:       a.cfg.Hy2Port,
			Hy2SNI:        a.cfg.Hy2SNI,
			Hy2Mport:      a.cfg.Hy2Mport,
			Hy2Insecure:   a.cfg.Hy2Insecure,
			Hy2CertSHA256: a.hy2CertSHA256,
			Health:        localHealth,
		})
		if !ok || hbResp == nil {
			fmt.Printf("[HubSync] ⚠️ 无法连接主控 Hub (%s): %s，30s 后重试...\n", a.cfg.PanelURL, fallbackText(a.hubClient.LastError, "网络超时"))
			a.hubState = "unreachable"
			sleepDur = 30 * time.Second
		} else if hub.IsPendingApproval(hbResp) {
			a.hubState = "pending"
			a.stopTunnel()
			if len(a.clients) > 0 {
				a.clients = nil
				a.coreMgr.ApplyConfig(a.buildConfig(false, ""))
			}
			sleepDur = 30 * time.Second
		} else if code := intFromMap(hbResp, "code", 200); code != 200 {
			fmt.Printf("[HubSync] ❌ 主控拒绝接入 (HTTP %d): %s\n", code, fmt.Sprint(hbResp["msg"]))
			a.hubState = "rejected"
			a.stopTunnel()
			if len(a.clients) > 0 {
				a.clients = nil
				a.coreMgr.ApplyConfig(a.buildConfig(false, ""))
			}
		} else {
			if a.hubState == "pending" || a.hubState == "rejected" {
				fmt.Println("[HubSync] ✅ 管理员审批已通过！节点正式接入集群。")
			}
			a.hubState = "approved"
			syncResp := a.hubClient.FetchSync()
			var nodeCfg map[string]any
			if syncResp != nil && syncResp.NodeConfig != nil {
				nodeCfg = syncResp.NodeConfig
			} else if nc, ok := hbResp["node_config"].(map[string]any); ok {
				nodeCfg = nc
			}
			hubMode := ""
			if nodeCfg != nil {
				if m, ok := nodeCfg["net_mode"].(string); ok {
					hubMode = m
				}
			}
			if hubMode == "" {
				if m, ok := hbResp["net_mode"].(string); ok {
					hubMode = m
				}
			}
			modeChanged := false
			if (hubMode == "direct" || hubMode == "reverse_wss") && hubMode != a.netMode {
				fmt.Printf("[HubSync] 🔀 应用 Hub 裁决网络模式: %s -> %s\n", a.netMode, hubMode)
				a.mu.Lock()
				a.netMode = hubMode
				a.mu.Unlock()
				modeChanged = true
			}
			if a.netMode == "reverse_wss" {
				a.ensureTunnel()
			} else {
				a.stopTunnel()
			}

			if nodeCfg != nil {
				prevHy2En := a.cfg.Hy2Enabled
				prevHy2Port := a.cfg.Hy2Port
				prevHy2SNI := a.cfg.Hy2SNI
				prevEffHy2SNI := a.cfg.EffectiveHy2SNI()
				prevHy2Mport := a.cfg.Hy2Mport
				prevHy2Pin := a.hy2CertSHA256
				if p := intFromMap(nodeCfg, "port", 0); p > 0 {
					a.cfg.Port = p
				}
				if d, ok := nodeCfg["dest"].(string); ok && strings.TrimSpace(d) != "" {
					a.cfg.Dest = strings.TrimSpace(d)
				}
				if rawSNIs, ok := nodeCfg["server_names"].([]any); ok && len(rawSNIs) > 0 {
					parts := make([]string, 0, len(rawSNIs))
					for _, item := range rawSNIs {
						if s := strings.TrimSpace(fmt.Sprint(item)); s != "" {
							parts = append(parts, s)
						}
					}
					if len(parts) > 0 {
						a.cfg.ServerNames = strings.Join(parts, ",")
					}
				}
				sid := a.shortID
				if s, ok := nodeCfg["sid"].(string); ok && strings.TrimSpace(s) != "" {
					sid = strings.TrimSpace(s)
				}
				if v, ok := nodeCfg["hy2_enabled"]; ok && v != nil {
					a.cfg.Hy2Enabled = boolFromAny(v, a.cfg.Hy2Enabled)
				}
				if p := intFromMap(nodeCfg, "hy2_port", 0); p > 0 {
					a.cfg.Hy2Port = p
				}
				if v, ok := nodeCfg["hy2_sni"]; ok && v != nil {
					if s, ok := v.(string); ok {
						a.cfg.Hy2SNI = strings.TrimSpace(s)
					}
				}
				if v, ok := nodeCfg["hy2_mport"]; ok && v != nil {
					a.cfg.Hy2Mport = strings.TrimSpace(fmt.Sprint(v))
				}
				if v, ok := nodeCfg["hy2_insecure"]; ok && v != nil {
					a.cfg.Hy2Insecure = boolFromAny(v, a.cfg.Hy2Insecure)
				}
				if v, ok := nodeCfg["block_cn"]; ok && v != nil {
					a.cfg.BlockCN = boolFromAny(v, a.cfg.BlockCN)
				}
				if v, ok := nodeCfg["cn_block_apps"]; ok && v != nil {
					a.cfg.CNBlockApps = strings.TrimSpace(fmt.Sprint(v))
				}
				if v, ok := nodeCfg["cn_block_domains"]; ok && v != nil {
					a.cfg.CNBlockDomains = strings.TrimSpace(fmt.Sprint(v))
				}
				if syncResp != nil {
					a.clients = syncResp.Users
				}
				applied := a.coreMgr.ApplyConfig(a.buildConfig(false, sid))
				hy2Changed := prevHy2En != a.cfg.Hy2Enabled || prevHy2Port != a.cfg.Hy2Port ||
					prevHy2SNI != a.cfg.Hy2SNI || prevEffHy2SNI != a.cfg.EffectiveHy2SNI() ||
					prevHy2Mport != a.cfg.Hy2Mport || prevHy2Pin != a.hy2CertSHA256
				if applied || modeChanged {
					hy2Info := "Hy2=关闭"
					if a.netMode == "direct" && a.cfg.Hy2Enabled {
						hy2Info = fmt.Sprintf("Hy2=UDP:%d", a.cfg.Hy2Port)
						if a.cfg.Hy2Mport != "" {
							hy2Info += "/mport=" + a.cfg.Hy2Mport
						}
					}
					cnInfo := "允许回国"
					if a.cfg.BlockCN {
						cnInfo = "全局禁回国"
					} else if a.cfg.CNBlockApps != "" || a.cfg.CNBlockDomains != "" {
						cnInfo = fmt.Sprintf("允许回国(精细禁用:%s)", strings.Trim(a.cfg.CNBlockApps+","+a.cfg.CNBlockDomains, ","))
					}
					fmt.Printf("[HubSync] ✅ 同步最新网络策略 (模式:%s, TCP:%d, dest:%s, %s, %s, 用户数:%d)\n",
						a.netMode, a.cfg.Port, a.cfg.Dest, hy2Info, cnInfo, len(a.clients))
				}
				if hy2Changed || modeChanged {
					time.Sleep(1500 * time.Millisecond)
					_, _ = a.hubClient.SendHeartbeat(hub.HeartbeatParams{
						NetMode:        a.netMode,
						PreferredMode:  a.cfg.NetMode,
						IP:             a.extIP,
						IPv4:           a.extIPv4,
						IPv6:           a.extIPv6,
						Port:           a.cfg.Port,
						Dest:           a.cfg.Dest,
						SNI:            a.cfg.FirstServerName(),
						ServerNames:    a.cfg.ServerNames,
						PBK:            a.pubKey,
						SID:            a.shortID,
						BlockCN:        a.cfg.BlockCN,
						CNBlockApps:    a.cfg.CNBlockApps,
						CNBlockDomains: a.cfg.CNBlockDomains,
						Hy2Enabled:     a.cfg.Hy2Enabled,
						Hy2Port:        a.cfg.Hy2Port,
						Hy2SNI:         a.cfg.Hy2SNI,
						Hy2Mport:       a.cfg.Hy2Mport,
						Hy2Insecure:    a.cfg.Hy2Insecure,
						Hy2CertSHA256:  a.hy2CertSHA256,
						Health:         a.evaluateHealth(),
					})
				}
			} else if modeChanged {
				a.coreMgr.ApplyConfig(a.buildConfig(false, ""))
			}

			if agg, err := stats.QueryUserTraffic(fmt.Sprintf("127.0.0.1:%d", a.cfg.StatsPort), "user>>>", true, 4*time.Second); err == nil && len(agg) > 0 {
				a.hubClient.ReportTraffic(agg)
			}
		}

		select {
		case <-a.stopCh:
			return
		case <-time.After(sleepDur):
		}
	}
}

func (a *App) watchdogLoop() {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-a.stopCh:
			return
		case <-ticker.C:
			a.coreMgr.PollWatchdog()
		}
	}
}

func (a *App) shutdown() {
	a.stopOnce.Do(func() {
		fmt.Println("\n[EdgeAgent] 接收到退出信号，正在执行优雅停机...")
		close(a.stopCh)
		a.stopTunnel()
		a.coreMgr.Stop()
		fmt.Println("[EdgeAgent] ✅ 核心已安全停止。")
	})
}

func intFromMap(m map[string]any, key string, def int) int {
	v, ok := m[key]
	if !ok || v == nil {
		return def
	}
	switch t := v.(type) {
	case float64:
		return int(t)
	case int:
		return t
	case string:
		return def
	default:
		return def
	}
}

func boolFromAny(v any, def bool) bool {
	switch t := v.(type) {
	case bool:
		return t
	case float64:
		return t != 0
	case int:
		return t != 0
	case string:
		return config.ParseBool(t, def)
	default:
		return def
	}
}

func main() {
	cfg := config.Load()
	if len(os.Args) > 1 && os.Args[1] == "--healthcheck" {
		os.Exit(health.RunCLIProbe(cfg.HealthPort, cfg.Port))
	}

	app := newApp(cfg)
	app.printBanner()

	isStandalone := cfg.PanelURL == ""
	if isStandalone {
		app.clients = []builder.UserClient{
			{ID: cfg.StandaloneUUID, Flow: "xtls-rprx-vision", Email: "admin@local.host"},
		}
	}
	app.coreMgr.ApplyConfig(app.buildConfig(isStandalone, ""))
	if isStandalone {
		app.writeStandaloneInfo()
	}
	app.coreMgr.Start()

	healthSrv := health.StartServer(cfg.HealthPort, app.evaluateHealth)
	go app.watchdogLoop()
	if !isStandalone {
		if app.netMode == "reverse_wss" {
			app.ensureTunnel()
		}
		go app.syncLoop()
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)
	<-sigCh

	app.shutdown()
	if healthSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = healthSrv.Shutdown(ctx)
		cancel()
	}
}
