package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Config struct {
	mu sync.RWMutex

	DataDir          string
	BackupDir        string
	HubConfigPath    string
	SecretKey        string
	DBPath           string
	DatabaseURL      string
	DBType           string
	MySQLHost        string
	MySQLPort        int
	MySQLUser        string
	MySQLPassword    string
	MySQLDatabase    string
	WebPort          int
	PublicPort       int
	PublicURL        string
	SeparateFrontend bool
	SSLEnable        bool
	AppMode          string
	SetupCompleted   bool

	DBPoolSize     int
	DBMaxOverflow  int
	DBPoolTimeout  int
	RateLimitOn    bool
	TrustProxy     string
	RateWhitelist  map[string]bool
	FakaAPIToken   string

	CacheMode            string
	CacheConfigSource    string
	RedisURL             string
	RedisHost            string
	RedisPort            int
	RedisPassword        string
	RedisDB              int
	RedisKeyPrefix       string
	RedisTimeoutSec      float64
	RedisCooldownSeconds int

	EdgeProbeTimeoutSec float64
	EdgeAllowNonPublic  bool

	loadedMtime   time.Time
	hasLoadedFile bool
	lastStatCheck time.Time
}

var (
	globalCfg *Config
	cfgOnce   sync.Once
)

func Get() *Config {
	cfgOnce.Do(func() {
		globalCfg = loadInitial()
	})
	globalCfg.ReloadIfChanged()
	return globalCfg
}

func envStr(key, def string) string {
	v, ok := os.LookupEnv(key)
	if !ok {
		return def
	}
	return strings.TrimSpace(v)
}

func envInt(key string, def int) int {
	v := envStr(key, "")
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func envFloat(key string, def float64) float64 {
	v := envStr(key, "")
	if v == "" {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return def
	}
	return f
}

func envBool(key string, def bool) bool {
	v := strings.ToLower(envStr(key, ""))
	if v == "" {
		return def
	}
	return v == "1" || v == "true" || v == "yes" || v == "on"
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func loadInitial() *Config {
	dataDir := envStr("DATA_DIR", "/data")
	sep := envBool("SEPARATE_FRONTEND", false)
	sslDefault := !sep
	secret := envStr("SECRET_KEY", "")
	if secret == "" {
		secret = "sec_" + randomHex(24)
	}
	fakaToken := envStr("FAKA_API_TOKEN", "")
	if fakaToken == "" {
		fakaToken = "faka_" + randomHex(12)
	}

	wl := map[string]bool{}
	for _, part := range strings.Split(envStr("RATE_LIMIT_WHITELIST", ""), ",") {
		p := strings.TrimSpace(strings.Trim(part, "[]"))
		if p != "" {
			wl[p] = true
		}
	}

	appMode := strings.ToLower(envStr("APP_MODE", "all"))
	if appMode != "all" && appMode != "user" && appMode != "admin" {
		appMode = "all"
	}

	c := &Config{
		DataDir:              dataDir,
		BackupDir:            envStr("BACKUP_DIR", filepath.Join(dataDir, "backups")),
		HubConfigPath:        envStr("HUB_CONFIG_PATH", filepath.Join(dataDir, "hub_config.json")),
		SecretKey:            secret,
		DBPath:               envStr("DB_PATH", filepath.Join(dataDir, "xray_web.db")),
		DatabaseURL:          envStr("DATABASE_URL", ""),
		DBType:               strings.ToLower(envStr("DB_TYPE", "")),
		MySQLHost:            envStr("MYSQL_HOST", ""),
		MySQLPort:            envInt("MYSQL_PORT", 3306),
		MySQLUser:            envStr("MYSQL_USER", ""),
		MySQLPassword:        envStr("MYSQL_PASSWORD", ""),
		MySQLDatabase:        envStr("MYSQL_DATABASE", "xray_web"),
		WebPort:              envInt("WEB_PORT", 8443),
		PublicPort:           envInt("PUBLIC_PORT", 0),
		PublicURL:            strings.TrimRight(envStr("PUBLIC_URL", ""), "/"),
		SeparateFrontend:     sep,
		SSLEnable:            envBool("SSL_ENABLE", sslDefault),
		AppMode:              appMode,
		DBPoolSize:           envInt("DB_POOL_SIZE", 10),
		DBMaxOverflow:        envInt("DB_MAX_OVERFLOW", 20),
		DBPoolTimeout:        envInt("DB_POOL_TIMEOUT", 30),
		RateLimitOn:          envBool("RATE_LIMIT_ENABLE", true),
		TrustProxy:           strings.ToLower(envStr("TRUST_PROXY", "auto")),
		RateWhitelist:        wl,
		FakaAPIToken:         fakaToken,
		RedisURL:             NormalizeRedisURL(envStr("REDIS_URL", "")),
		RedisHost:            envStr("REDIS_HOST", ""),
		RedisPort:            envInt("REDIS_PORT", 6379),
		RedisPassword:        envStr("REDIS_PASSWORD", ""),
		RedisDB:              envInt("REDIS_DB", 0),
		RedisKeyPrefix:       NormalizeRedisKeyPrefix(envStr("REDIS_KEY_PREFIX", "xray_hub:")),
		RedisTimeoutSec:      clampFloat(envFloat("REDIS_TIMEOUT", 1.5), 0.3, 15.0),
		RedisCooldownSeconds: clampInt(envInt("REDIS_COOLDOWN_SECONDS", 30), 5, 600),
		EdgeProbeTimeoutSec:  clampFloat(envFloat("EDGE_AGENT_PROBE_TIMEOUT", 2.0), 0.5, 10.0),
		EdgeAllowNonPublic:   envBool("EDGE_AGENT_ALLOW_NON_PUBLIC_PROBE", false),
	}
	if c.RedisURL != "" || c.RedisHost != "" {
		c.CacheMode = "redis"
		c.CacheConfigSource = "env"
	} else {
		c.CacheMode = "sql_cache"
		c.CacheConfigSource = "default"
	}
	c.loadHubConfigLocked()
	return c
}

func clampFloat(v, minV, maxV float64) float64 {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func clampInt(v, minV, maxV int) int {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func NormalizeRedisKeyPrefix(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "xray_hub:"
	}
	if !strings.HasSuffix(p, ":") {
		p += ":"
	}
	return p
}

func NormalizeRedisURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "redis://" + s
	}
	return s
}

func BuildRedisURL(host string, port int, password string, dbIdx int) string {
	h := strings.TrimSpace(strings.Trim(host, "[]"))
	if h == "" {
		return ""
	}
	if port <= 0 || port > 65535 {
		port = 6379
	}
	if dbIdx < 0 || dbIdx > 15 {
		dbIdx = 0
	}
	if strings.Contains(h, ":") {
		h = "[" + h + "]"
	}
	u := &url.URL{
		Scheme: "redis",
		Host:   fmt.Sprintf("%s:%d", h, port),
		Path:   fmt.Sprintf("/%d", dbIdx),
	}
	if password != "" {
		u.User = url.UserPassword("", password)
	}
	return u.String()
}

func MaskRedisURL(raw string) string {
	s := NormalizeRedisURL(raw)
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil {
		return s
	}
	if u.User != nil {
		if _, hasPwd := u.User.Password(); hasPwd {
			username := u.User.Username()
			u.User = url.UserPassword(username, "******")
		}
	}
	return u.String()
}

func BuildMySQLURL(host string, port int, user, password, database string) string {
	if port <= 0 {
		port = 3306
	}
	h := strings.TrimSpace(host)
	if h == "" {
		h = "127.0.0.1"
	}
	dbName := strings.TrimSpace(database)
	if dbName == "" {
		dbName = "xray_web"
	}
	u := &url.URL{
		Scheme:   "mysql",
		User:     url.UserPassword(user, password),
		Host:     fmt.Sprintf("%s:%d", h, port),
		Path:     "/" + dbName,
		RawQuery: "charset=utf8mb4&parseTime=false",
	}
	return u.String()
}

func ParseMySQLDSN(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "mysql+pymysql://")
	s = strings.TrimPrefix(s, "mysql+mysqldb://")
	s = strings.TrimPrefix(s, "mysql://")
	if !strings.Contains(s, "@") && strings.Contains(s, "tcp(") {
		return s, nil
	}
	u, err := url.Parse("mysql://" + s)
	if err != nil {
		return "", err
	}
	user := ""
	pass := ""
	if u.User != nil {
		user = u.User.Username()
		pass, _ = u.User.Password()
	}
	host := u.Host
	if host == "" {
		host = "127.0.0.1:3306"
	} else if !strings.Contains(host, ":") || (strings.HasPrefix(host, "[") && !strings.Contains(host, "]:")) {
		host += ":3306"
	}
	dbName := strings.TrimPrefix(u.Path, "/")
	if dbName == "" {
		dbName = "xray_web"
	}
	return fmt.Sprintf("%s:%s@tcp(%s)/%s?charset=utf8mb4&timeout=10s&readTimeout=30s&writeTimeout=30s", user, pass, host, dbName), nil
}

func (c *Config) loadHubConfigLocked() {
	path := c.HubConfigPath
	if path == "" {
		return
	}
	fi, err := os.Stat(path)
	if err != nil {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return
	}
	c.loadedMtime = fi.ModTime()
	c.hasLoadedFile = true

	if v, ok := m["setup_completed"].(bool); ok {
		c.SetupCompleted = v
	}
	if v, ok := m["db_type"].(string); ok && strings.TrimSpace(v) != "" {
		c.DBType = strings.ToLower(strings.TrimSpace(v))
	}
	if v, ok := m["database_url"].(string); ok {
		c.DatabaseURL = strings.TrimSpace(v)
	}
	if v, ok := m["db_path"].(string); ok && strings.TrimSpace(v) != "" {
		c.DBPath = strings.TrimSpace(v)
	}
	if v, ok := m["mysql_host"].(string); ok {
		c.MySQLHost = strings.TrimSpace(v)
	}
	if v, ok := m["mysql_port"].(float64); ok && v > 0 {
		c.MySQLPort = int(v)
	}
	if v, ok := m["mysql_user"].(string); ok {
		c.MySQLUser = strings.TrimSpace(v)
	}
	if v, ok := m["mysql_password"].(string); ok {
		c.MySQLPassword = v
	}
	if v, ok := m["mysql_database"].(string); ok && strings.TrimSpace(v) != "" {
		c.MySQLDatabase = strings.TrimSpace(v)
	}
	if v, ok := m["public_url"].(string); ok {
		c.PublicURL = strings.TrimRight(strings.TrimSpace(v), "/")
	}
	if v, ok := m["public_port"].(float64); ok {
		c.PublicPort = int(v)
	}
	if v, ok := m["app_mode"].(string); ok {
		mode := strings.ToLower(strings.TrimSpace(v))
		if mode == "all" || mode == "user" || mode == "admin" {
			c.AppMode = mode
		}
	}

	if v, ok := m["cache_mode"].(string); ok {
		cm := strings.ToLower(strings.TrimSpace(v))
		if cm == "redis" {
			c.CacheMode = "redis"
			c.CacheConfigSource = "hub_config"
		} else if cm == "sql_cache" || cm == "" {
			c.CacheMode = "sql_cache"
			c.CacheConfigSource = "hub_config"
		}
	}
	if v, ok := m["redis_url"].(string); ok {
		c.RedisURL = NormalizeRedisURL(v)
	}
	if v, ok := m["redis_host"].(string); ok {
		c.RedisHost = strings.TrimSpace(v)
	}
	if v, ok := m["redis_port"].(float64); ok && v > 0 {
		c.RedisPort = int(v)
	}
	if v, ok := m["redis_password"].(string); ok {
		c.RedisPassword = v
	}
	if v, ok := m["redis_db"].(float64); ok && v >= 0 {
		c.RedisDB = int(v)
	}
	if v, ok := m["redis_key_prefix"].(string); ok {
		c.RedisKeyPrefix = NormalizeRedisKeyPrefix(v)
	}
	if v, ok := m["redis_timeout"].(float64); ok && v > 0 {
		c.RedisTimeoutSec = clampFloat(v, 0.3, 15.0)
	}
	if v, ok := m["redis_cooldown_seconds"].(float64); ok && v > 0 {
		c.RedisCooldownSeconds = clampInt(int(v), 5, 600)
	}
}

func (c *Config) ReloadIfChanged() {
	now := time.Now()
	c.mu.RLock()
	if now.Sub(c.lastStatCheck) < time.Second {
		c.mu.RUnlock()
		return
	}
	path := c.HubConfigPath
	c.mu.RUnlock()

	c.mu.Lock()
	defer c.mu.Unlock()
	c.lastStatCheck = now
	if path == "" {
		return
	}
	fi, err := os.Stat(path)
	if err != nil {
		return
	}
	if !c.hasLoadedFile || !fi.ModTime().Equal(c.loadedMtime) {
		c.loadHubConfigLocked()
	}
}

func (c *Config) SaveHubConfig(patch map[string]any) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	path := c.HubConfigPath
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	cur := map[string]any{}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &cur)
	}
	for k, v := range patch {
		cur[k] = v
	}

	raw, err := json.MarshalIndent(cur, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Chmod(path, 0o600)
	c.hasLoadedFile = false
	c.loadHubConfigLocked()
	return nil
}

func (c *Config) ReadHubConfigRaw() ([]byte, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	b, err := os.ReadFile(c.HubConfigPath)
	if err != nil {
		return nil, false
	}
	return b, true
}

func (c *Config) DBDialect() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	u := strings.ToLower(c.DatabaseURL)
	if strings.HasPrefix(u, "mysql") || c.DBType == "mysql" || (c.MySQLHost != "" && c.DBType != "sqlite" && !strings.HasPrefix(u, "sqlite")) {
		return "mysql"
	}
	return "sqlite"
}

func (c *Config) EffectiveDBPath() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if strings.HasPrefix(strings.ToLower(c.DatabaseURL), "sqlite:///") {
		return strings.TrimPrefix(c.DatabaseURL, "sqlite:///")
	}
	if c.DBPath != "" {
		return c.DBPath
	}
	return "/data/xray_web.db"
}

func (c *Config) EffectiveMySQLDSN() (string, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if strings.HasPrefix(strings.ToLower(c.DatabaseURL), "mysql") {
		return ParseMySQLDSN(c.DatabaseURL)
	}
	u := BuildMySQLURL(c.MySQLHost, c.MySQLPort, c.MySQLUser, c.MySQLPassword, c.MySQLDatabase)
	return ParseMySQLDSN(u)
}

func (c *Config) EffectiveRedisURL() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.CacheMode == "sql_cache" {
		return ""
	}
	if c.RedisURL != "" {
		return NormalizeRedisURL(c.RedisURL)
	}
	if c.RedisHost != "" {
		return BuildRedisURL(c.RedisHost, c.RedisPort, c.RedisPassword, c.RedisDB)
	}
	return ""
}

func (c *Config) CacheConfigSummary() map[string]any {
	c.mu.RLock()
	defer c.mu.RUnlock()
	hasPwd := c.RedisPassword != ""
	if !hasPwd && c.RedisURL != "" {
		if u, err := url.Parse(NormalizeRedisURL(c.RedisURL)); err == nil && u.User != nil {
			if p, ok := u.User.Password(); ok && p != "" {
				hasPwd = true
			}
		}
	}
	mode := c.CacheMode
	if mode != "redis" {
		mode = "sql_cache"
	}
	maskedURL := MaskRedisURL(c.RedisURL)
	if maskedURL == "" && c.RedisHost != "" {
		maskedURL = MaskRedisURL(BuildRedisURL(c.RedisHost, c.RedisPort, c.RedisPassword, c.RedisDB))
	}
	return map[string]any{
		"cache_mode":             mode,
		"source":                 c.CacheConfigSource,
		"config_source":          c.CacheConfigSource,
		"hub_config_path":        c.HubConfigPath,
		"redis_url_masked":       maskedURL,
		"has_redis_url":          c.RedisURL != "",
		"using_custom_url":       c.RedisURL != "",
		"redis_host":             c.RedisHost,
		"redis_port":             c.RedisPort,
		"redis_db":               c.RedisDB,
		"has_redis_password":     hasPwd,
		"redis_key_prefix":       c.RedisKeyPrefix,
		"redis_timeout":          c.RedisTimeoutSec,
		"redis_cooldown_seconds": c.RedisCooldownSeconds,
	}
}
