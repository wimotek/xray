package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Config holds runtime configuration for both xray and singbox edge cores.
type Config struct {
	CoreType         string // "xray" or "singbox"
	DataDir          string
	RuleSetDir       string
	CoreBinary       string
	ConfigFile       string
	NodeIDFile       string
	NodeKeyFile      string
	PublicKeyFile    string
	PrivateKeyFile   string
	ShortIDFile      string
	ClientInfoFile   string
	AutoHy2CertFile  string
	AutoHy2KeyFile   string
	PanelURL         string
	BootstrapToken   string
	Port             int
	LocalBridgePort  int
	StatsPort        int
	HealthPort       int
	Dest             string
	ServerNames      string
	BlockCN          bool
	CNBlockApps      string
	CNBlockDomains   string
	Hy2Enabled       bool
	Hy2Port          int
	Hy2SNI           string
	Hy2Mport         string
	Hy2Masquerade    string
	Hy2UpMbps        int
	Hy2DownMbps      int
	Hy2CertPath      string
	Hy2KeyPath       string
	Hy2Insecure      bool
	NetMode          string
	ReverseTunnelEnv bool
	LogLevel         string
	CertPinSHA256    string
	StandaloneUUID   string
}

func ParseBool(raw string, def bool) bool {
	val := strings.ToLower(strings.TrimSpace(raw))
	if val == "" {
		return def
	}
	switch val {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return def
	}
}

func parseInt(raw string, def int) int {
	val := strings.TrimSpace(raw)
	if val == "" {
		return def
	}
	n, err := strconv.Atoi(val)
	if err != nil {
		return def
	}
	return n
}

func normalizeCoreType(raw string) string {
	val := strings.ToLower(strings.TrimSpace(raw))
	if val == "singbox" || val == "sing-box" {
		return "singbox"
	}
	return "xray"
}

func normalizeLogLevel(coreType, raw string) string {
	val := strings.ToLower(strings.TrimSpace(raw))
	if coreType == "singbox" {
		if val == "warning" {
			val = "warn"
		}
		switch val {
		case "trace", "debug", "info", "warn", "error", "fatal", "panic":
			return val
		default:
			return "warn"
		}
	}
	if val == "warn" {
		val = "warning"
	}
	switch val {
	case "debug", "info", "warning", "error", "none":
		return val
	default:
		return "warning"
	}
}

func Load() *Config {
	coreType := normalizeCoreType(os.Getenv("CORE_TYPE"))
	dataDir := strings.TrimSpace(os.Getenv("DATA_DIR"))
	if dataDir == "" {
		dataDir = "/data"
	}
	ruleSetDir := strings.TrimSpace(os.Getenv("RULE_SET_DIR"))
	if ruleSetDir == "" {
		ruleSetDir = "/usr/share/sing-box/rule-set"
	}
	coreBin := strings.TrimSpace(os.Getenv("CORE_BINARY"))
	if coreBin == "" {
		if coreType == "singbox" {
			coreBin = "/usr/bin/sing-box"
		} else {
			coreBin = "/usr/bin/xray"
		}
	}

	port := parseInt(os.Getenv("PORT"), 443)
	if port <= 0 || port > 65535 {
		port = 443
	}
	hy2DefaultEnabled := coreType == "singbox"
	hy2CertPath := strings.TrimSpace(os.Getenv("HY2_CERT_PATH"))
	hy2KeyPath := strings.TrimSpace(os.Getenv("HY2_KEY_PATH"))
	defaultInsecure := !(hy2CertPath != "" && hy2KeyPath != "")

	dest := strings.TrimSpace(os.Getenv("DEST"))
	if dest == "" {
		dest = "www.microsoft.com:443"
	}
	serverNames := strings.TrimSpace(os.Getenv("SERVER_NAMES"))
	if serverNames == "" {
		serverNames = "www.microsoft.com"
	}
	hy2SNI := strings.TrimSpace(os.Getenv("HY2_SNI"))
	hy2Masq := strings.TrimSpace(os.Getenv("HY2_MASQUERADE"))
	if hy2Masq == "" {
		hy2Masq = "https://www.bing.com"
	}
	bootstrap := strings.TrimSpace(os.Getenv("CLUSTER_TOKEN"))
	if bootstrap == "" {
		bootstrap = strings.TrimSpace(os.Getenv("NODE_KEY"))
	}
	netMode := strings.ToLower(strings.TrimSpace(os.Getenv("NET_MODE")))
	if netMode == "" {
		netMode = "auto"
	}
	standaloneUUID := strings.TrimSpace(os.Getenv("UUID"))
	if standaloneUUID == "" {
		standaloneUUID = "11111111-2222-3333-4444-555555555555"
	}

	return &Config{
		CoreType:         coreType,
		DataDir:          dataDir,
		RuleSetDir:       ruleSetDir,
		CoreBinary:       coreBin,
		ConfigFile:       filepath.Join(dataDir, "config.json"),
		NodeIDFile:       filepath.Join(dataDir, "node_id.txt"),
		NodeKeyFile:      filepath.Join(dataDir, "node_key.txt"),
		PublicKeyFile:    filepath.Join(dataDir, "public_key.txt"),
		PrivateKeyFile:   filepath.Join(dataDir, "private_key.txt"),
		ShortIDFile:      filepath.Join(dataDir, "short_id.txt"),
		ClientInfoFile:   filepath.Join(dataDir, "client_info.txt"),
		AutoHy2CertFile:  filepath.Join(dataDir, "hy2_cert.pem"),
		AutoHy2KeyFile:   filepath.Join(dataDir, "hy2_key.pem"),
		PanelURL:         strings.TrimRight(strings.TrimSpace(os.Getenv("PANEL_URL")), "/"),
		BootstrapToken:   bootstrap,
		Port:             port,
		LocalBridgePort:  parseInt(os.Getenv("LOCAL_BRIDGE_PORT"), 10086),
		StatsPort:        parseInt(os.Getenv("STATS_PORT"), 10085),
		HealthPort:       parseInt(os.Getenv("HEALTH_PORT"), 10087),
		Dest:             dest,
		ServerNames:      serverNames,
		BlockCN:          ParseBool(os.Getenv("BLOCK_CN"), false),
		CNBlockApps:      strings.TrimSpace(os.Getenv("CN_BLOCK_APPS")),
		CNBlockDomains:   strings.TrimSpace(os.Getenv("CN_BLOCK_DOMAINS")),
		Hy2Enabled:       ParseBool(os.Getenv("HY2_ENABLED"), hy2DefaultEnabled),
		Hy2Port:          parseInt(os.Getenv("HY2_PORT"), port),
		Hy2SNI:           hy2SNI,
		Hy2Mport:         strings.TrimSpace(os.Getenv("HY2_MPORT")),
		Hy2Masquerade:    hy2Masq,
		Hy2UpMbps:        parseInt(os.Getenv("HY2_UP_MBPS"), 0),
		Hy2DownMbps:      parseInt(os.Getenv("HY2_DOWN_MBPS"), 0),
		Hy2CertPath:      hy2CertPath,
		Hy2KeyPath:       hy2KeyPath,
		Hy2Insecure:      ParseBool(os.Getenv("HY2_INSECURE"), defaultInsecure),
		NetMode:          netMode,
		ReverseTunnelEnv: ParseBool(os.Getenv("EDGE_AGENT_REVERSE_TUNNEL"), false),
		LogLevel:         normalizeLogLevel(coreType, os.Getenv("LOG_LEVEL")),
		CertPinSHA256:    strings.TrimSpace(os.Getenv("EDGE_AGENT_CERTIFICATE_PIN_SHA256")),
		StandaloneUUID:   standaloneUUID,
	}
}

func (c *Config) ServerNameList() []string {
	var names []string
	for _, item := range strings.Split(c.ServerNames, ",") {
		clean := strings.TrimSpace(strings.Split(item, ":")[0])
		if clean != "" {
			names = append(names, clean)
		}
	}
	if len(names) == 0 {
		return []string{"www.microsoft.com"}
	}
	return names
}

func (c *Config) FirstServerName() string {
	return c.ServerNameList()[0]
}

// EffectiveHy2SNI returns the explicit HY2_SNI override if configured,
// otherwise automatically aligns with REALITY's primary server name.
func (c *Config) EffectiveHy2SNI() string {
	if s := strings.TrimSpace(c.Hy2SNI); s != "" {
		return s
	}
	return c.FirstServerName()
}

func (c *Config) EffectiveHy2CertPaths() (string, string) {
	if c.Hy2CertPath != "" && c.Hy2KeyPath != "" {
		return c.Hy2CertPath, c.Hy2KeyPath
	}
	return c.AutoHy2CertFile, c.AutoHy2KeyFile
}
