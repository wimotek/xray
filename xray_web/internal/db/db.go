package db

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "github.com/go-sql-driver/mysql"
	_ "modernc.org/sqlite"

	"wimotek/hub-go/internal/cache"
	"wimotek/hub-go/internal/config"
	"wimotek/hub-go/internal/models"
)

type Store struct {
	mu            sync.RWMutex
	sqlDB         *sql.DB
	dialect       string
	settingsMu    sync.RWMutex
	settingsCache map[string]settingEntry
	nodesMu       sync.RWMutex
	nodesCache    []models.Node
	nodesCacheExp time.Time
}

type settingEntry struct {
	val    string
	expire time.Time
}

var (
	global *Store
	once   sync.Once
)

func Get() *Store {
	once.Do(func() {
		global = &Store{
			settingsCache: map[string]settingEntry{},
		}
	})
	return global
}

const (
	pbkdf2Prefix = "pbkdf2_sha256"
	pbkdf2Iter   = 100000
	pbkdf2KeyLen = 32
)

func pbkdf2SHA256(password, salt []byte, iter, keyLen int) []byte {
	hashLen := sha256.Size
	numBlocks := (keyLen + hashLen - 1) / hashLen
	dk := make([]byte, 0, numBlocks*hashLen)
	var buf [4]byte
	for block := 1; block <= numBlocks; block++ {
		binary.BigEndian.PutUint32(buf[:], uint32(block))
		prf := hmac.New(sha256.New, password)
		_, _ = prf.Write(salt)
		_, _ = prf.Write(buf[:])
		u := prf.Sum(nil)
		t := make([]byte, len(u))
		copy(t, u)
		for i := 2; i <= iter; i++ {
			prf.Reset()
			_, _ = prf.Write(u)
			u = prf.Sum(u[:0])
			for j := range t {
				t[j] ^= u[j]
			}
		}
		dk = append(dk, t...)
	}
	return dk[:keyLen]
}

// HashPwd derives a salted PBKDF2-HMAC-SHA256 password hash using pure Go stdlib.
func HashPwd(pwd string) string {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	dk := pbkdf2SHA256([]byte(pwd), salt, pbkdf2Iter, pbkdf2KeyLen)
	return fmt.Sprintf("%s$%d$%s$%s", pbkdf2Prefix, pbkdf2Iter, hex.EncodeToString(salt), hex.EncodeToString(dk))
}

// VerifyPwd checks a plaintext password against a PBKDF2-HMAC-SHA256 or legacy SHA-256 hash.
// needsUpgrade is true when the password matches a legacy or lower-iteration hash and should be re-hashed in storage.
func VerifyPwd(pwd, storedHash string) (ok bool, needsUpgrade bool) {
	storedHash = strings.TrimSpace(storedHash)
	if pwd == "" || storedHash == "" {
		return false, false
	}
	if strings.HasPrefix(storedHash, pbkdf2Prefix+"$") {
		parts := strings.Split(storedHash, "$")
		if len(parts) != 4 {
			return false, false
		}
		iter, err := strconv.Atoi(parts[1])
		if err != nil || iter < 1000 || iter > 2000000 {
			return false, false
		}
		salt, err1 := hex.DecodeString(parts[2])
		wantDK, err2 := hex.DecodeString(parts[3])
		if err1 != nil || err2 != nil || len(salt) == 0 || len(wantDK) == 0 {
			return false, false
		}
		gotDK := pbkdf2SHA256([]byte(pwd), salt, iter, len(wantDK))
		if subtle.ConstantTimeCompare(gotDK, wantDK) == 1 {
			return true, iter < pbkdf2Iter
		}
		return false, false
	}
	if len(storedHash) == 64 {
		sum := sha256.Sum256([]byte(pwd))
		legacyHex := hex.EncodeToString(sum[:])
		if subtle.ConstantTimeCompare([]byte(strings.ToLower(storedHash)), []byte(legacyHex)) == 1 {
			return true, true
		}
	}
	return false, false
}

func RandHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func NewUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func (s *Store) DB() *sql.DB {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sqlDB
}

func (s *Store) Dialect() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.dialect == "" {
		return config.Get().DBDialect()
	}
	return s.dialect
}

func (s *Store) ResetEngine() error {
	s.mu.Lock()
	old := s.sqlDB
	s.sqlDB = nil
	s.dialect = ""
	s.mu.Unlock()
	s.clearLocalSettings()
	s.InvalidateNodesCache()
	if old != nil {
		return old.Close()
	}
	return nil
}

func (s *Store) open() (*sql.DB, string, error) {
	cfg := config.Get()
	dialect := cfg.DBDialect()
	if dialect == "mysql" {
		dsn, err := cfg.EffectiveMySQLDSN()
		if err != nil {
			return nil, dialect, err
		}
		d, err := sql.Open("mysql", dsn)
		if err != nil {
			return nil, dialect, err
		}
		maxOpen := cfg.DBPoolSize + cfg.DBMaxOverflow
		if maxOpen < 10 {
			maxOpen = 30
		}
		d.SetMaxOpenConns(maxOpen)
		d.SetMaxIdleConns(max(5, cfg.DBPoolSize))
		d.SetConnMaxLifetime(30 * time.Minute)
		if err := d.Ping(); err != nil {
			_ = d.Close()
			return nil, dialect, err
		}
		return d, dialect, nil
	}

	dbPath := cfg.EffectiveDBPath()
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, dialect, err
	}
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(30000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=cache_size(-16000)&_pragma=temp_store(MEMORY)&_pragma=mmap_size(67108864)&_pragma=foreign_keys(ON)", dbPath)
	d, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, dialect, err
	}
	d.SetMaxOpenConns(1)
	d.SetMaxIdleConns(1)
	if err := d.Ping(); err != nil {
		_ = d.Close()
		return nil, dialect, err
	}
	return d, "sqlite", nil
}

func (s *Store) InitDB(forceReload bool) error {
	s.mu.Lock()
	if s.sqlDB != nil && !forceReload {
		s.mu.Unlock()
		return nil
	}
	old := s.sqlDB
	s.sqlDB = nil
	s.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}

	d, dialect, err := s.open()
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.sqlDB = d
	s.dialect = dialect
	s.mu.Unlock()

	if err := s.createSchema(); err != nil {
		return err
	}
	s.seedDefaults()
	cache.Get().SetStore(s)
	return nil
}

func TestDatabaseConnection(dbType, rawURL, dbPath, host string, port int, user, password, database string) (bool, string) {
	if strings.ToLower(dbType) == "mysql" || strings.HasPrefix(strings.ToLower(rawURL), "mysql") {
		src := rawURL
		if src == "" {
			src = config.BuildMySQLURL(host, port, user, password, database)
		}
		dsn, err := config.ParseMySQLDSN(src)
		if err != nil {
			return false, fmt.Sprintf("MySQL 连接串无效: %v", err)
		}
		d, err := sql.Open("mysql", dsn)
		if err != nil {
			return false, fmt.Sprintf("MySQL 打开失败: %v", err)
		}
		defer d.Close()
		if err := d.Ping(); err != nil {
			return false, fmt.Sprintf("MySQL 连通测试失败: %v", err)
		}
		return true, "MySQL 数据库连通测试成功！"
	}
	p := dbPath
	if strings.HasPrefix(strings.ToLower(rawURL), "sqlite:///") {
		p = strings.TrimPrefix(rawURL, "sqlite:///")
	}
	if p == "" {
		p = "/data/xray_web.db"
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return false, fmt.Sprintf("SQLite 目录不可写: %v", err)
	}
	d, err := sql.Open("sqlite", fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)", p))
	if err != nil {
		return false, fmt.Sprintf("SQLite 打开失败: %v", err)
	}
	defer d.Close()
	var n int
	if err := d.QueryRow("SELECT 1").Scan(&n); err != nil {
		return false, fmt.Sprintf("SQLite 读写测试失败: %v", err)
	}
	return true, fmt.Sprintf("SQLite 数据库文件就绪 (%s)", p)
}

func (s *Store) createSchema() error {
	d := s.DB()
	if d == nil {
		return fmt.Errorf("db not initialized")
	}
	isMySQL := s.Dialect() == "mysql"
	var stmts []string
	if isMySQL {
		stmts = []string{
			`CREATE TABLE IF NOT EXISTS users (
				id INT AUTO_INCREMENT PRIMARY KEY,
				username VARCHAR(128) NOT NULL UNIQUE,
				password_hash VARCHAR(255) NOT NULL,
				uuid VARCHAR(64) NOT NULL,
				email VARCHAR(191) NOT NULL UNIQUE,
				traffic_limit_mb BIGINT DEFAULT 1024,
				used_mb DOUBLE DEFAULT 0,
				expire_date VARCHAR(64) DEFAULT '',
				role VARCHAR(32) DEFAULT 'user',
				status INT DEFAULT 1,
				is_verified INT DEFAULT 1,
				serverchan_key VARCHAR(255) DEFAULT '',
				notify_type VARCHAR(32) DEFAULT 'email',
				is_monthly INT DEFAULT 0,
				reset_day INT DEFAULT 1,
				user_group VARCHAR(64) DEFAULT 'default',
				referral_code VARCHAR(64) DEFAULT '',
				invited_by VARCHAR(128) DEFAULT '',
				referral_count INT DEFAULT 0,
				referral_bonus_gb DOUBLE DEFAULT 0,
				referral_bonus_days INT DEFAULT 0
			) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS nodes (
				id INT AUTO_INCREMENT PRIMARY KEY,
				node_id VARCHAR(128) NOT NULL UNIQUE,
				node_key VARCHAR(255) DEFAULT '',
				pending_key VARCHAR(255) DEFAULT '',
				name VARCHAR(255) DEFAULT '',
				ip VARCHAR(255) DEFAULT '',
				port INT DEFAULT 443,
				dest VARCHAR(255) DEFAULT '',
				sni VARCHAR(255) DEFAULT '',
				server_names TEXT,
				pbk VARCHAR(255) DEFAULT '',
				sid VARCHAR(64) DEFAULT '',
				status INT DEFAULT 1,
				last_heartbeat VARCHAR(64) DEFAULT '',
				allow_all INT DEFAULT 1,
				allowed_groups TEXT,
				allowed_users TEXT,
				is_approved INT DEFAULT 1,
				node_public_key TEXT,
				key_lock_status VARCHAR(32) DEFAULT 'unlocked',
				last_challenge_nonce VARCHAR(128) DEFAULT '',
				last_nonce_created_at VARCHAR(64) DEFAULT '',
				net_mode VARCHAR(32) DEFAULT 'direct',
				tunnel_uuid VARCHAR(64) DEFAULT '',
				tunnel_status VARCHAR(64) DEFAULT '',
				last_heartbeat_ts DOUBLE DEFAULT 0,
				agent_health TEXT,
				last_probe TEXT,
				core_type VARCHAR(32) DEFAULT 'xray',
				hy2_enabled INT DEFAULT 0,
				hy2_port INT DEFAULT 0,
				hy2_sni VARCHAR(255) DEFAULT '',
				hy2_insecure INT DEFAULT 1,
				hy2_cert_sha256 VARCHAR(128) DEFAULT '',
				hy2_mport VARCHAR(128) DEFAULT '',
				block_cn INT DEFAULT 0,
				cn_block_apps TEXT,
				cn_block_domains TEXT
			) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS cards (
				code VARCHAR(128) PRIMARY KEY,
				traffic_gb INT DEFAULT 50,
				days INT DEFAULT 30,
				is_used INT DEFAULT 0,
				used_by VARCHAR(128) NULL,
				created_at VARCHAR(64) DEFAULT '',
				used_at VARCHAR(64) DEFAULT '',
				is_monthly INT DEFAULT 0
			) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS verify_codes (
				id INT AUTO_INCREMENT PRIMARY KEY,
				email VARCHAR(191) NOT NULL,
				code VARCHAR(32) NOT NULL,
				created_at VARCHAR(64) DEFAULT ''
			) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS captchas (
				id VARCHAR(64) PRIMARY KEY,
				answer VARCHAR(64) NOT NULL,
				expire_at DOUBLE DEFAULT 0,
				created_at DOUBLE DEFAULT 0
			) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS ip_security_limits (
				ip VARCHAR(128) PRIMARY KEY,
				fail_count INT DEFAULT 0,
				lock_until DOUBLE DEFAULT 0,
				last_attempt DOUBLE DEFAULT 0
			) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS system_settings (
				` + "`key`" + ` VARCHAR(191) PRIMARY KEY,
				value LONGTEXT
			) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS notify_logs (
				id INT AUTO_INCREMENT PRIMARY KEY,
				username VARCHAR(128) NOT NULL,
				warn_type VARCHAR(191) NOT NULL,
				sent_date VARCHAR(64) DEFAULT ''
			) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS audit_logs (
				id INT AUTO_INCREMENT PRIMARY KEY,
				level VARCHAR(32) DEFAULT 'info',
				event_type VARCHAR(128) DEFAULT '',
				node_id VARCHAR(128) DEFAULT '',
				node_name VARCHAR(255) DEFAULT '',
				ip VARCHAR(128) DEFAULT '',
				message TEXT,
				created_at VARCHAR(64) DEFAULT ''
			) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS user_audit_logs (
				id INT AUTO_INCREMENT PRIMARY KEY,
				username VARCHAR(128) NOT NULL,
				category VARCHAR(32) NOT NULL,
				action VARCHAR(64) DEFAULT '',
				level VARCHAR(32) DEFAULT 'info',
				ip VARCHAR(128) DEFAULT '',
				user_agent VARCHAR(255) DEFAULT '',
				node_id VARCHAR(128) DEFAULT '',
				node_name VARCHAR(255) DEFAULT '',
				amount_mb DOUBLE DEFAULT 0,
				card_code VARCHAR(128) DEFAULT '',
				detail TEXT,
				created_at VARCHAR(64) DEFAULT ''
			) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
			`CREATE TABLE IF NOT EXISTS kv_cache (
				cache_key VARCHAR(191) PRIMARY KEY,
				cache_val LONGTEXT,
				expire_at DOUBLE DEFAULT 0
			) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		}
	} else {
		stmts = []string{
			`CREATE TABLE IF NOT EXISTS users (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				username TEXT NOT NULL UNIQUE,
				password_hash TEXT NOT NULL,
				uuid TEXT NOT NULL,
				email TEXT NOT NULL UNIQUE,
				traffic_limit_mb INTEGER DEFAULT 1024,
				used_mb REAL DEFAULT 0,
				expire_date TEXT DEFAULT '',
				role TEXT DEFAULT 'user',
				status INTEGER DEFAULT 1,
				is_verified INTEGER DEFAULT 1,
				serverchan_key TEXT DEFAULT '',
				notify_type TEXT DEFAULT 'email',
				is_monthly INTEGER DEFAULT 0,
				reset_day INTEGER DEFAULT 1,
				user_group TEXT DEFAULT 'default',
				referral_code TEXT DEFAULT '',
				invited_by TEXT DEFAULT '',
				referral_count INTEGER DEFAULT 0,
				referral_bonus_gb REAL DEFAULT 0,
				referral_bonus_days INTEGER DEFAULT 0
			)`,
			`CREATE TABLE IF NOT EXISTS nodes (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				node_id TEXT NOT NULL UNIQUE,
				node_key TEXT DEFAULT '',
				pending_key TEXT DEFAULT '',
				name TEXT DEFAULT '',
				ip TEXT DEFAULT '',
				port INTEGER DEFAULT 443,
				dest TEXT DEFAULT '',
				sni TEXT DEFAULT '',
				server_names TEXT DEFAULT '',
				pbk TEXT DEFAULT '',
				sid TEXT DEFAULT '',
				status INTEGER DEFAULT 1,
				last_heartbeat TEXT DEFAULT '',
				allow_all INTEGER DEFAULT 1,
				allowed_groups TEXT DEFAULT '',
				allowed_users TEXT DEFAULT '',
				is_approved INTEGER DEFAULT 1,
				node_public_key TEXT DEFAULT '',
				key_lock_status TEXT DEFAULT 'unlocked',
				last_challenge_nonce TEXT DEFAULT '',
				last_nonce_created_at TEXT DEFAULT '',
				net_mode TEXT DEFAULT 'direct',
				tunnel_uuid TEXT DEFAULT '',
				tunnel_status TEXT DEFAULT '',
				last_heartbeat_ts REAL DEFAULT 0,
				agent_health TEXT DEFAULT '',
				last_probe TEXT DEFAULT '',
				core_type TEXT DEFAULT 'xray',
				hy2_enabled INTEGER DEFAULT 0,
				hy2_port INTEGER DEFAULT 0,
				hy2_sni TEXT DEFAULT '',
				hy2_insecure INTEGER DEFAULT 1,
				hy2_cert_sha256 TEXT DEFAULT '',
				hy2_mport TEXT DEFAULT '',
				block_cn INTEGER DEFAULT 0,
				cn_block_apps TEXT DEFAULT '',
				cn_block_domains TEXT DEFAULT ''
			)`,
			`CREATE TABLE IF NOT EXISTS cards (
				code TEXT PRIMARY KEY,
				traffic_gb INTEGER DEFAULT 50,
				days INTEGER DEFAULT 30,
				is_used INTEGER DEFAULT 0,
				used_by TEXT NULL,
				created_at TEXT DEFAULT '',
				used_at TEXT DEFAULT '',
				is_monthly INTEGER DEFAULT 0
			)`,
			`CREATE TABLE IF NOT EXISTS verify_codes (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				email TEXT NOT NULL,
				code TEXT NOT NULL,
				created_at TEXT DEFAULT ''
			)`,
			`CREATE TABLE IF NOT EXISTS captchas (
				id TEXT PRIMARY KEY,
				answer TEXT NOT NULL,
				expire_at REAL DEFAULT 0,
				created_at REAL DEFAULT 0
			)`,
			`CREATE TABLE IF NOT EXISTS ip_security_limits (
				ip TEXT PRIMARY KEY,
				fail_count INTEGER DEFAULT 0,
				lock_until REAL DEFAULT 0,
				last_attempt REAL DEFAULT 0
			)`,
			`CREATE TABLE IF NOT EXISTS system_settings (
				key TEXT PRIMARY KEY,
				value TEXT DEFAULT ''
			)`,
			`CREATE TABLE IF NOT EXISTS notify_logs (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				username TEXT NOT NULL,
				warn_type TEXT NOT NULL,
				sent_date TEXT DEFAULT ''
			)`,
			`CREATE TABLE IF NOT EXISTS audit_logs (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				level TEXT DEFAULT 'info',
				event_type TEXT DEFAULT '',
				node_id TEXT DEFAULT '',
				node_name TEXT DEFAULT '',
				ip TEXT DEFAULT '',
				message TEXT DEFAULT '',
				created_at TEXT DEFAULT ''
			)`,
			`CREATE TABLE IF NOT EXISTS user_audit_logs (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				username TEXT NOT NULL,
				category TEXT NOT NULL,
				action TEXT DEFAULT '',
				level TEXT DEFAULT 'info',
				ip TEXT DEFAULT '',
				user_agent TEXT DEFAULT '',
				node_id TEXT DEFAULT '',
				node_name TEXT DEFAULT '',
				amount_mb REAL DEFAULT 0,
				card_code TEXT DEFAULT '',
				detail TEXT DEFAULT '',
				created_at TEXT DEFAULT ''
			)`,
			`CREATE TABLE IF NOT EXISTS kv_cache (
				cache_key TEXT PRIMARY KEY,
				cache_val TEXT DEFAULT '',
				expire_at REAL DEFAULT 0
			)`,
		}
	}
	for _, stmt := range stmts {
		if _, err := d.Exec(stmt); err != nil {
			return fmt.Errorf("createSchema failed: %w", err)
		}
	}
	s.ensureLegacyColumns()
	s.ensureIndexes()
	return nil
}

func (s *Store) ensureIndexes() {
	d := s.DB()
	if d == nil {
		return
	}
	if s.Dialect() == "mysql" {
		mysqlIdxs := []string{
			"CREATE INDEX idx_users_uuid ON users(uuid)",
			"CREATE INDEX idx_users_status_verified ON users(status, is_verified)",
			"CREATE INDEX idx_users_referral_code ON users(referral_code)",
			"CREATE INDEX idx_cards_used_created ON cards(is_used, created_at)",
			"CREATE INDEX idx_audit_logs_created ON audit_logs(created_at)",
			"CREATE INDEX idx_user_audit_user_cat_created ON user_audit_logs(username, category, created_at)",
			"CREATE INDEX idx_user_audit_created ON user_audit_logs(created_at)",
			"CREATE INDEX idx_notify_logs_user_type ON notify_logs(username, warn_type)",
			"CREATE INDEX idx_kv_cache_expire ON kv_cache(expire_at)",
		}
		for _, stmt := range mysqlIdxs {
			_, _ = d.Exec(stmt)
		}
		return
	}
	sqliteIdxs := []string{
		"CREATE INDEX IF NOT EXISTS idx_users_uuid ON users(uuid)",
		"CREATE INDEX IF NOT EXISTS idx_users_status_verified ON users(status, is_verified)",
		"CREATE INDEX IF NOT EXISTS idx_users_referral_code ON users(referral_code)",
		"CREATE INDEX IF NOT EXISTS idx_cards_used_created ON cards(is_used, created_at)",
		"CREATE INDEX IF NOT EXISTS idx_audit_logs_created ON audit_logs(created_at)",
		"CREATE INDEX IF NOT EXISTS idx_user_audit_user_cat_created ON user_audit_logs(username, category, created_at)",
		"CREATE INDEX IF NOT EXISTS idx_user_audit_created ON user_audit_logs(created_at)",
		"CREATE INDEX IF NOT EXISTS idx_notify_logs_user_type ON notify_logs(username, warn_type)",
		"CREATE INDEX IF NOT EXISTS idx_kv_cache_expire ON kv_cache(expire_at)",
	}
	for _, stmt := range sqliteIdxs {
		_, _ = d.Exec(stmt)
	}
}

func (s *Store) ensureLegacyColumns() {
	d := s.DB()
	if d == nil {
		return
	}
	nodeCols := []struct {
		name string
		def  string
	}{
		{"last_heartbeat_ts", "DOUBLE DEFAULT 0"},
		{"agent_health", "TEXT"},
		{"last_probe", "TEXT"},
		{"core_type", "VARCHAR(32) DEFAULT 'xray'"},
		{"hy2_enabled", "INT DEFAULT 0"},
		{"hy2_port", "INT DEFAULT 0"},
		{"hy2_sni", "VARCHAR(255) DEFAULT ''"},
		{"hy2_insecure", "INT DEFAULT 1"},
		{"hy2_cert_sha256", "VARCHAR(128) DEFAULT ''"},
		{"hy2_mport", "VARCHAR(128) DEFAULT ''"},
		{"block_cn", "INT DEFAULT 0"},
		{"cn_block_apps", "TEXT"},
		{"cn_block_domains", "TEXT"},
	}
	for _, col := range nodeCols {
		_, _ = d.Exec(fmt.Sprintf("ALTER TABLE nodes ADD COLUMN %s %s", col.name, col.def))
	}
}

func (s *Store) seedDefaults() {
	if s.GetSetting("cluster_token", "") == "" {
		s.SetSetting("cluster_token", "ctk_"+RandHex(16))
	}
	if s.GetSetting("faka_api_token", "") == "" {
		s.SetSetting("faka_api_token", config.Get().FakaAPIToken)
	}
}

func (s *Store) IsSetupRequired() bool {
	if config.Get().SetupCompleted {
		return false
	}
	if strings.EqualFold(s.GetSetting("setup_completed", ""), "true") {
		return false
	}
	d := s.DB()
	if d == nil {
		return true
	}
	var cnt int
	if err := d.QueryRow("SELECT COUNT(*) FROM users WHERE role = 'admin'").Scan(&cnt); err == nil && cnt > 0 {
		return false
	}
	return true
}

func (s *Store) keyCol() string {
	if s.Dialect() == "mysql" {
		return "`key`"
	}
	return "key"
}

func (s *Store) clearLocalSettings() {
	s.settingsMu.Lock()
	s.settingsCache = map[string]settingEntry{}
	s.settingsMu.Unlock()
}

const settingsCacheTTL = 30 * time.Second

func (s *Store) GetSetting(key, def string) string {
	now := time.Now()
	s.settingsMu.RLock()
	if ent, ok := s.settingsCache[key]; ok && now.Before(ent.expire) {
		s.settingsMu.RUnlock()
		if ent.val == "" {
			return def
		}
		return ent.val
	}
	s.settingsMu.RUnlock()

	if raw, ok := cache.Get().Get("setting:" + key); ok {
		s.settingsMu.Lock()
		s.settingsCache[key] = settingEntry{val: raw, expire: now.Add(settingsCacheTTL)}
		s.settingsMu.Unlock()
		if raw == "" {
			return def
		}
		return raw
	}

	d := s.DB()
	if d == nil {
		return def
	}
	var val sql.NullString
	err := d.QueryRow(fmt.Sprintf("SELECT value FROM system_settings WHERE %s = ?", s.keyCol()), key).Scan(&val)
	if err != nil {
		s.settingsMu.Lock()
		s.settingsCache[key] = settingEntry{val: "", expire: now.Add(settingsCacheTTL)}
		s.settingsMu.Unlock()
		return def
	}
	v := val.String
	_ = cache.Get().Set("setting:"+key, v, 300)
	s.settingsMu.Lock()
	s.settingsCache[key] = settingEntry{val: v, expire: now.Add(settingsCacheTTL)}
	s.settingsMu.Unlock()
	if v == "" {
		return def
	}
	return v
}

func (s *Store) GetSettingsBatch(defaults map[string]string) map[string]string {
	out := make(map[string]string, len(defaults))
	if len(defaults) == 0 {
		return out
	}
	now := time.Now()
	var misses []string
	s.settingsMu.RLock()
	for k, def := range defaults {
		if ent, ok := s.settingsCache[k]; ok && now.Before(ent.expire) {
			if ent.val == "" {
				out[k] = def
			} else {
				out[k] = ent.val
			}
		} else {
			misses = append(misses, k)
		}
	}
	s.settingsMu.RUnlock()
	if len(misses) == 0 {
		return out
	}
	d := s.DB()
	if d == nil {
		for _, k := range misses {
			out[k] = defaults[k]
		}
		return out
	}
	ph := make([]string, len(misses))
	args := make([]any, len(misses))
	for i, k := range misses {
		ph[i] = "?"
		args[i] = k
	}
	found := make(map[string]string, len(misses))
	query := fmt.Sprintf("SELECT %s, value FROM system_settings WHERE %s IN (%s)", s.keyCol(), s.keyCol(), strings.Join(ph, ","))
	if rows, err := d.Query(query, args...); err == nil {
		defer rows.Close()
		for rows.Next() {
			var k string
			var val sql.NullString
			if rows.Scan(&k, &val) == nil {
				found[k] = val.String
			}
		}
	}
	exp := now.Add(settingsCacheTTL)
	s.settingsMu.Lock()
	for _, k := range misses {
		v := found[k]
		s.settingsCache[k] = settingEntry{val: v, expire: exp}
		if v == "" {
			out[k] = defaults[k]
		} else {
			out[k] = v
		}
	}
	s.settingsMu.Unlock()
	return out
}

func (s *Store) SetSetting(key, val string) {
	_ = s.SetSettingsBatch(map[string]string{key: val})
}

func (s *Store) SetSettingsBatch(items map[string]string) error {
	d := s.DB()
	if d == nil {
		return fmt.Errorf("db not initialized")
	}
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	for k, v := range items {
		if err := UpsertSettingTx(tx, s.Dialect(), k, v); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	now := time.Now()
	s.settingsMu.Lock()
	for k, v := range items {
		s.settingsCache[k] = settingEntry{val: v, expire: now.Add(settingsCacheTTL)}
	}
	s.settingsMu.Unlock()
	for k, v := range items {
		_ = cache.Get().Set("setting:"+k, v, 300)
	}
	return nil
}

func UpsertSettingTx(tx *sql.Tx, dialect, key, val string) error {
	if dialect == "mysql" {
		_, err := tx.Exec(
			"INSERT INTO system_settings (`key`, value) VALUES (?, ?) ON DUPLICATE KEY UPDATE value = VALUES(value)",
			key, val,
		)
		return err
	}
	_, err := tx.Exec(
		"INSERT INTO system_settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
		key, val,
	)
	return err
}

func (s *Store) InvalidateUsersCache() {
	cache.Get().Delete("cluster:active_users")
}

func (s *Store) InvalidateNodesCache() {
	s.nodesMu.Lock()
	s.nodesCache = nil
	s.nodesCacheExp = time.Time{}
	s.nodesMu.Unlock()
	cache.Get().Delete("cluster:nodes")
}

func (s *Store) GetCachedActiveUsers() []models.User {
	var users []models.User
	if cache.Get().GetJSON("cluster:active_users", &users) {
		return users
	}
	d := s.DB()
	if d == nil {
		return nil
	}
	rows, err := d.Query(`SELECT id, username, uuid, email, traffic_limit_mb, COALESCE(used_mb,0),
		COALESCE(expire_date,''), COALESCE(role,'user'), COALESCE(status,1), COALESCE(is_verified,1),
		COALESCE(user_group,'default') FROM users WHERE status = 1 AND is_verified = 1`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	for rows.Next() {
		var u models.User
		if err := rows.Scan(&u.ID, &u.Username, &u.UUID, &u.Email, &u.TrafficLimitMB, &u.UsedMB,
			&u.ExpireDate, &u.Role, &u.Status, &u.IsVerified, &u.UserGroup); err == nil {
			users = append(users, u)
		}
	}
	_ = cache.Get().SetJSON("cluster:active_users", users, 30)
	return users
}

func (s *Store) GetCachedNodes() []models.Node {
	var nodes []models.Node
	if cache.Get().GetJSON("cluster:nodes", &nodes) {
		return nodes
	}
	nodes = s.ListAllNodes()
	_ = cache.Get().SetJSON("cluster:nodes", nodes, 30)
	return nodes
}

func (s *Store) ListAllNodes() []models.Node {
	now := time.Now()
	s.nodesMu.RLock()
	if s.nodesCache != nil && now.Before(s.nodesCacheExp) {
		out := make([]models.Node, len(s.nodesCache))
		copy(out, s.nodesCache)
		s.nodesMu.RUnlock()
		return out
	}
	s.nodesMu.RUnlock()

	d := s.DB()
	if d == nil {
		return nil
	}
	rows, err := d.Query(`SELECT ` + NodeSelectCols + ` FROM nodes ORDER BY id ASC`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []models.Node{}
	for rows.Next() {
		if n, err := ScanNode(rows); err == nil {
			out = append(out, n)
		}
	}
	cp := make([]models.Node, len(out))
	copy(cp, out)
	s.nodesMu.Lock()
	s.nodesCache = cp
	s.nodesCacheExp = now.Add(10 * time.Second)
	s.nodesMu.Unlock()
	return out
}

const NodeSelectCols = `id, node_id, COALESCE(node_key,''), COALESCE(pending_key,''), COALESCE(name,''),
	COALESCE(ip,''), COALESCE(port,443), COALESCE(dest,''), COALESCE(sni,''), COALESCE(server_names,''),
	COALESCE(pbk,''), COALESCE(sid,''), COALESCE(status,1), COALESCE(last_heartbeat,''),
	COALESCE(allow_all,1), COALESCE(allowed_groups,''), COALESCE(allowed_users,''),
	COALESCE(is_approved,1), COALESCE(node_public_key,''), COALESCE(key_lock_status,'unlocked'),
	COALESCE(last_challenge_nonce,''), COALESCE(last_nonce_created_at,''),
	COALESCE(net_mode,'direct'), COALESCE(tunnel_uuid,''), COALESCE(tunnel_status,''),
	COALESCE(last_heartbeat_ts,0), COALESCE(agent_health,''), COALESCE(last_probe,''),
	COALESCE(core_type,'xray'), COALESCE(hy2_enabled,0), COALESCE(hy2_port,0),
	COALESCE(hy2_sni,''), COALESCE(hy2_insecure,1), COALESCE(hy2_cert_sha256,''),
	COALESCE(hy2_mport,''), COALESCE(block_cn,0), COALESCE(cn_block_apps,''), COALESCE(cn_block_domains,'')`

const UserSelectCols = `id, username, COALESCE(password_hash,''), COALESCE(uuid,''), COALESCE(email,''),
	COALESCE(traffic_limit_mb,0), COALESCE(used_mb,0), COALESCE(expire_date,''), COALESCE(role,'user'),
	COALESCE(status,1), COALESCE(is_verified,1), COALESCE(serverchan_key,''), COALESCE(notify_type,'email'),
	COALESCE(is_monthly,0), COALESCE(reset_day,1), COALESCE(user_group,'default'),
	COALESCE(referral_code,''), COALESCE(invited_by,''), COALESCE(referral_count,0),
	COALESCE(referral_bonus_gb,0), COALESCE(referral_bonus_days,0)`

type scanner interface {
	Scan(dest ...any) error
}

func ScanNode(row scanner) (models.Node, error) {
	var n models.Node
	err := row.Scan(
		&n.ID, &n.NodeID, &n.NodeKey, &n.PendingKey, &n.Name,
		&n.IP, &n.Port, &n.Dest, &n.SNI, &n.ServerNames,
		&n.PBK, &n.SID, &n.Status, &n.LastHeartbeat,
		&n.AllowAll, &n.AllowedGroups, &n.AllowedUsers,
		&n.IsApproved, &n.NodePublicKey, &n.KeyLockStatus,
		&n.LastChallengeNonce, &n.LastNonceCreatedAt,
		&n.NetMode, &n.TunnelUUID, &n.TunnelStatus,
		&n.LastHeartbeatTS, &n.AgentHealth, &n.LastProbe,
		&n.CoreType, &n.Hy2Enabled, &n.Hy2Port,
		&n.Hy2SNI, &n.Hy2Insecure, &n.Hy2CertSHA256,
		&n.Hy2Mport, &n.BlockCN, &n.CNBlockApps, &n.CNBlockDomains,
	)
	return n, err
}

func ScanUser(row scanner) (models.User, error) {
	var u models.User
	err := row.Scan(
		&u.ID, &u.Username, &u.PasswordHash, &u.UUID, &u.Email,
		&u.TrafficLimitMB, &u.UsedMB, &u.ExpireDate, &u.Role,
		&u.Status, &u.IsVerified, &u.ServerChanKey, &u.NotifyType,
		&u.IsMonthly, &u.ResetDay, &u.UserGroup,
		&u.ReferralCode, &u.InvitedBy, &u.ReferralCount,
		&u.ReferralBonusGB, &u.ReferralBonusDays,
	)
	return u, err
}

func (s *Store) AddAuditLog(level, eventType, nodeID, nodeName, ip, message string) {
	d := s.DB()
	if d == nil {
		return
	}
	nowStr := time.Now().Format("2006-01-02 15:04:05")
	_, _ = d.Exec(
		"INSERT INTO audit_logs (level, event_type, node_id, node_name, ip, message, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
		level, eventType, nodeID, nodeName, ip, message, nowStr,
	)
}

func (s *Store) AddUserAuditLog(username, category, action, level, ip, userAgent, nodeID, nodeName string, amountMB float64, cardCode, detail string) {
	d := s.DB()
	if d == nil || strings.TrimSpace(username) == "" {
		return
	}
	if level == "" {
		level = "info"
	}
	if len(userAgent) > 220 {
		userAgent = userAgent[:220]
	}
	nowStr := time.Now().Format("2006-01-02 15:04:05")
	_, _ = d.Exec(
		`INSERT INTO user_audit_logs
			(username, category, action, level, ip, user_agent, node_id, node_name, amount_mb, card_code, detail, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		username, category, action, level, ip, userAgent, nodeID, nodeName, amountMB, cardCode, detail, nowStr,
	)
}

// --- cache.SQLStore implementation ---

func (s *Store) KVGet(key string, now float64) (string, bool) {
	d := s.DB()
	if d == nil {
		return "", false
	}
	var val sql.NullString
	var exp float64
	if err := d.QueryRow("SELECT cache_val, expire_at FROM kv_cache WHERE cache_key = ?", key).Scan(&val, &exp); err != nil {
		return "", false
	}
	if exp > 0 && exp < now {
		_, _ = d.Exec("DELETE FROM kv_cache WHERE cache_key = ?", key)
		return "", false
	}
	return val.String, true
}

func (s *Store) KVSet(key, val string, expireAt float64) error {
	d := s.DB()
	if d == nil {
		return fmt.Errorf("db not initialized")
	}
	if s.Dialect() == "mysql" {
		_, err := d.Exec(
			"INSERT INTO kv_cache (cache_key, cache_val, expire_at) VALUES (?, ?, ?) ON DUPLICATE KEY UPDATE cache_val = VALUES(cache_val), expire_at = VALUES(expire_at)",
			key, val, expireAt,
		)
		return err
	}
	_, err := d.Exec(
		"INSERT INTO kv_cache (cache_key, cache_val, expire_at) VALUES (?, ?, ?) ON CONFLICT(cache_key) DO UPDATE SET cache_val = excluded.cache_val, expire_at = excluded.expire_at",
		key, val, expireAt,
	)
	return err
}

func (s *Store) KVDelete(keys ...string) error {
	d := s.DB()
	if d == nil || len(keys) == 0 {
		return nil
	}
	ph := make([]string, len(keys))
	args := make([]any, len(keys))
	for i, k := range keys {
		ph[i] = "?"
		args[i] = k
	}
	_, err := d.Exec("DELETE FROM kv_cache WHERE cache_key IN ("+strings.Join(ph, ",")+")", args...)
	return err
}

func (s *Store) KVDeletePrefix(prefix string) (int64, error) {
	d := s.DB()
	if d == nil {
		return 0, nil
	}
	res, err := d.Exec("DELETE FROM kv_cache WHERE cache_key LIKE ?", prefix+"%")
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) KVPop(key string, now float64) (string, bool) {
	d := s.DB()
	if d == nil {
		return "", false
	}
	tx, err := d.Begin()
	if err != nil {
		return "", false
	}
	var val sql.NullString
	var exp float64
	if err := tx.QueryRow("SELECT cache_val, expire_at FROM kv_cache WHERE cache_key = ?", key).Scan(&val, &exp); err != nil {
		_ = tx.Rollback()
		return "", false
	}
	_, _ = tx.Exec("DELETE FROM kv_cache WHERE cache_key = ?", key)
	if err := tx.Commit(); err != nil {
		return "", false
	}
	if exp > 0 && exp < now {
		return "", false
	}
	return val.String, true
}

func (s *Store) KVIncrWithTTL(key string, ttl int, now float64) (int64, error) {
	d := s.DB()
	if d == nil {
		return 1, nil
	}
	tx, err := d.Begin()
	if err != nil {
		return 1, err
	}
	var val sql.NullString
	var exp float64
	var cur int64
	err = tx.QueryRow("SELECT cache_val, expire_at FROM kv_cache WHERE cache_key = ?", key).Scan(&val, &exp)
	if err == nil && (exp == 0 || exp >= now) {
		_, _ = fmt.Sscanf(val.String, "%d", &cur)
		cur++
		_, err = tx.Exec("UPDATE kv_cache SET cache_val = ? WHERE cache_key = ?", fmt.Sprintf("%d", cur), key)
	} else {
		cur = 1
		newExp := now + float64(ttl)
		if s.Dialect() == "mysql" {
			_, err = tx.Exec(
				"INSERT INTO kv_cache (cache_key, cache_val, expire_at) VALUES (?, ?, ?) ON DUPLICATE KEY UPDATE cache_val = VALUES(cache_val), expire_at = VALUES(expire_at)",
				key, "1", newExp,
			)
		} else {
			_, err = tx.Exec(
				"INSERT INTO kv_cache (cache_key, cache_val, expire_at) VALUES (?, ?, ?) ON CONFLICT(cache_key) DO UPDATE SET cache_val = excluded.cache_val, expire_at = excluded.expire_at",
				key, "1", newExp,
			)
		}
	}
	if err != nil {
		_ = tx.Rollback()
		return 1, err
	}
	if err := tx.Commit(); err != nil {
		return 1, err
	}
	return cur, nil
}

func (s *Store) KVCleanupExpired(now float64) (int64, error) {
	d := s.DB()
	if d == nil {
		return 0, nil
	}
	res, err := d.Exec("DELETE FROM kv_cache WHERE expire_at > 0 AND expire_at < ?", now)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) KVCountActive(now float64) int64 {
	d := s.DB()
	if d == nil {
		return 0
	}
	var cnt int64
	if err := d.QueryRow("SELECT COUNT(*) FROM kv_cache WHERE expire_at <= 0 OR expire_at >= ?", now).Scan(&cnt); err != nil {
		return 0
	}
	return cnt
}
