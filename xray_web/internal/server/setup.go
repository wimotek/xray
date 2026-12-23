package server

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"wimotek/hub-go/internal/cache"
	"wimotek/hub-go/internal/common"
	"wimotek/hub-go/internal/config"
	"wimotek/hub-go/internal/db"
)

func buildRedisURLFromPayload(data map[string]any) string {
	if !boolField(data, "redis_enabled", false) {
		return ""
	}
	if u := config.NormalizeRedisURL(strField(data, "redis_url")); u != "" {
		return u
	}
	return config.BuildRedisURL(strField(data, "redis_host"), intField(data, "redis_port", 6379), strField(data, "redis_password"), intField(data, "redis_db", 0))
}

func (s *Server) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	if !db.Get().IsSetupRequired() {
		writeJSON(w, http.StatusOK, map[string]any{"code": 200, "setup_required": false})
		return
	}
	cfg := config.Get()
	_, pubPort, pubURL := common.ResolvePublicEndpoint(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"code":           200,
		"setup_required": true,
		"defaults": map[string]any{
			"db_type":              cfg.DBDialect(),
			"db_path":              cfg.EffectiveDBPath(),
			"mysql_host":           orDef(cfg.MySQLHost, "127.0.0.1"),
			"mysql_port":           orDefInt(cfg.MySQLPort, 3306),
			"mysql_user":           orDef(cfg.MySQLUser, "xray_web"),
			"mysql_database":       orDef(cfg.MySQLDatabase, "xray_web"),
			"redis_enabled":        cfg.EffectiveRedisURL() != "",
			"redis_url":            cfg.RedisURL,
			"redis_host":           orDef(cfg.RedisHost, "127.0.0.1"),
			"redis_port":           orDefInt(cfg.RedisPort, 6379),
			"redis_db":             cfg.RedisDB,
			"app_mode":             orDef(cfg.AppMode, "all"),
			"web_port":             cfg.WebPort,
			"detected_public_url":  pubURL,
			"detected_public_port": pubPort,
			"public_url":           cfg.PublicURL,
			"public_port":          cfg.PublicPort,
			"admin_username":       "admin",
			"admin_email":          "admin@system.local",
			"cluster_token":        "ctk_" + db.RandHex(16),
			"tofu_enabled":         true,
			"node_auto_approve":    true,
		},
	})
}

func (s *Server) handleSetupTestDB(w http.ResponseWriter, r *http.Request) {
	if !db.Get().IsSetupRequired() {
		writeJSON(w, http.StatusForbidden, map[string]any{"code": 403, "msg": "系统已完成初始化，安装向导已锁定"})
		return
	}
	data := decodeJSON(r)
	ok, msg := db.TestDatabaseConnection(
		strField(data, "db_type"),
		strField(data, "database_url"),
		orDef(strField(data, "db_path"), config.Get().EffectiveDBPath()),
		orDef(strField(data, "mysql_host"), "127.0.0.1"),
		intField(data, "mysql_port", 3306),
		orDef(strField(data, "mysql_user"), "root"),
		strField(data, "mysql_password"),
		orDef(strField(data, "mysql_database"), "xray_web"),
	)
	code := 200
	if !ok {
		code = 400
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": code, "msg": msg})
}

func (s *Server) handleSetupTestRedis(w http.ResponseWriter, r *http.Request) {
	if !db.Get().IsSetupRequired() {
		writeJSON(w, http.StatusForbidden, map[string]any{"code": 403, "msg": "系统已完成初始化，安装向导已锁定"})
		return
	}
	data := decodeJSON(r)
	data["redis_enabled"] = true
	ok, msg := cache.TestRedisConnection(buildRedisURLFromPayload(data))
	code := 200
	if !ok {
		code = 400
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": code, "msg": msg})
}

func (s *Server) handleSetupComplete(w http.ResponseWriter, r *http.Request) {
	if !db.Get().IsSetupRequired() {
		writeJSON(w, http.StatusForbidden, map[string]any{"code": 403, "msg": "系统已完成初始化，禁止重复提交安装向导"})
		return
	}
	data := decodeJSON(r)
	adminUser := orDef(strField(data, "admin_username"), "admin")
	adminPwd := strField(data, "admin_password")
	adminEmail := strings.ToLower(orDef(strField(data, "admin_email"), adminUser+"@system.local"))

	if len(adminUser) < 2 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "管理员用户名至少 2 位字符"})
		return
	}
	if len(adminPwd) < 6 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "为保证安全，管理员密码至少需要 6 位字符"})
		return
	}
	if !strings.Contains(adminEmail, "@") {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "请输入有效的管理员邮箱"})
		return
	}
	dbType := strings.ToLower(orDef(strField(data, "db_type"), "sqlite"))
	if dbType != "sqlite" && dbType != "mysql" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "不支持的数据库类型"})
		return
	}
	cfg := config.Get()
	dbPath := orDef(strField(data, "db_path"), cfg.EffectiveDBPath())
	rawDBURL := strField(data, "database_url")
	if dbType == "mysql" && rawDBURL == "" {
		rawDBURL = config.BuildMySQLURL(
			orDef(strField(data, "mysql_host"), "127.0.0.1"),
			intField(data, "mysql_port", 3306),
			orDef(strField(data, "mysql_user"), "root"),
			strField(data, "mysql_password"),
			orDef(strField(data, "mysql_database"), "xray_web"),
		)
	} else if dbType == "sqlite" {
		rawDBURL = "sqlite:///" + dbPath
	}
	if ok, msg := db.TestDatabaseConnection(dbType, rawDBURL, dbPath, strField(data, "mysql_host"), intField(data, "mysql_port", 3306), strField(data, "mysql_user"), strField(data, "mysql_password"), strField(data, "mysql_database")); !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": msg})
		return
	}
	redisOn := boolField(data, "redis_enabled", false)
	if redisOn {
		if ok, msg := cache.TestRedisConnection(buildRedisURLFromPayload(data)); !ok {
			writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "Redis 测试未通过: " + msg})
			return
		}
	}
	appMode := strings.ToLower(orDef(strField(data, "app_mode"), "all"))
	if appMode != "all" && appMode != "user" && appMode != "admin" {
		appMode = "all"
	}
	pubPort := intField(data, "public_port", 0)
	if pubPort < 0 || pubPort > 65535 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "对外映射端口需在 0 ~ 65535 之间"})
		return
	}
	clusterToken := orDef(strField(data, "cluster_token"), "ctk_"+db.RandHex(16))
	tofuOn := boolField(data, "tofu_enabled", true)
	autoApprove := boolField(data, "node_auto_approve", true)
	notice := strField(data, "system_notice")

	prevRaw, hadFile := cfg.ReadHubConfigRaw()
	cacheMode := "sql_cache"
	if redisOn {
		cacheMode = "redis"
	}
	patch := map[string]any{
		"setup_completed": false,
		"db_type":         dbType,
		"database_url":    rawDBURL,
		"db_path":         dbPath,
		"mysql_host":      strField(data, "mysql_host"),
		"mysql_port":      intField(data, "mysql_port", 3306),
		"mysql_user":      strField(data, "mysql_user"),
		"mysql_password":  strField(data, "mysql_password"),
		"mysql_database":  orDef(strField(data, "mysql_database"), "xray_web"),
		"cache_mode":      cacheMode,
		"redis_url":       config.NormalizeRedisURL(strField(data, "redis_url")),
		"redis_host":      strField(data, "redis_host"),
		"redis_port":      intField(data, "redis_port", 6379),
		"redis_password":  strField(data, "redis_password"),
		"redis_db":        intField(data, "redis_db", 0),
		"public_url":      strings.TrimRight(strField(data, "public_url"), "/"),
		"public_port":     pubPort,
		"app_mode":        appMode,
	}
	rollback := func(err error) {
		if hadFile {
			_ = os.WriteFile(cfg.HubConfigPath, prevRaw, 0o600)
		} else {
			_ = os.Remove(cfg.HubConfigPath)
		}
		writeJSON(w, http.StatusInternalServerError, map[string]any{"code": 500, "msg": fmt.Sprintf("初始化写入数据库失败，已自动回滚可重试: %v", err)})
	}
	if err := cfg.SaveHubConfig(patch); err != nil {
		rollback(err)
		return
	}
	store := db.Get()
	_ = store.ResetEngine()
	if err := store.InitDB(true); err != nil {
		rollback(err)
		return
	}
	cache.Get().ResetClient()

	d := store.DB()
	tenYears := time.Now().Add(3650 * 24 * time.Hour).Format("2006-01-02 15:04:05")
	var adminID int64
	if err := d.QueryRow("SELECT id FROM users WHERE role = 'admin' ORDER BY id ASC LIMIT 1").Scan(&adminID); err == nil {
		_, err = d.Exec("UPDATE users SET username=?, password_hash=?, email=?, status=1, is_verified=1 WHERE id=?",
			adminUser, db.HashPwd(adminPwd), adminEmail, adminID)
		if err != nil {
			rollback(err)
			return
		}
	} else {
		_, err = d.Exec(`INSERT INTO users (username,password_hash,uuid,email,traffic_limit_mb,used_mb,expire_date,role,status,is_verified,user_group,notify_type,is_monthly,reset_day,referral_code)
			VALUES (?,?,?,?,1048576,0,?,'admin',1,1,'admin','email',0,1,?)`,
			adminUser, db.HashPwd(adminPwd), db.NewUUID(), adminEmail, tenYears, strings.ToUpper(db.RandHex(4)))
		if err != nil {
			rollback(err)
			return
		}
	}
	_ = store.SetSettingsBatch(map[string]string{
		"cluster_token":     clusterToken,
		"tofu_enabled":      boolStr(tofuOn),
		"node_auto_approve": boolStr(autoApprove),
		"system_notice":     notice,
		"setup_completed":   "true",
	})
	_ = cfg.SaveHubConfig(map[string]any{"setup_completed": true})
	cache.Get().DeletePrefix("setting:")

	writeJSON(w, http.StatusOK, map[string]any{
		"code": 200,
		"msg":  "Hub 安装初始化完成！正在进入登录台...",
		"data": map[string]any{
			"db_dialect":     cfg.DBDialect(),
			"cache_backend":  cache.Get().Status()["backend"],
			"admin_username": adminUser,
		},
	})
}

func orDef(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func orDefInt(v, def int) int {
	if v == 0 {
		return def
	}
	return v
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
