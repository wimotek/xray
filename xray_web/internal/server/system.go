package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"wimotek/hub-go/internal/backup"
	"wimotek/hub-go/internal/cache"
	"wimotek/hub-go/internal/cert"
	"wimotek/hub-go/internal/common"
	"wimotek/hub-go/internal/config"
	"wimotek/hub-go/internal/db"
	"wimotek/hub-go/internal/notify"
	"wimotek/hub-go/internal/scheduler"
	"wimotek/hub-go/internal/version"
)

func (s *Server) handleSystemInfo(w http.ResponseWriter, r *http.Request) {
	cfg := config.Get()
	_, pubPort, pubURL := common.ResolvePublicEndpoint(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"code": 200,
		"data": map[string]any{
			"version":            version.Version,
			"commit":             version.Commit,
			"build_time":         version.BuildTime,
			"setup_required":     db.Get().IsSetupRequired(),
			"mode":               cfg.AppMode,
			"separate_frontend":  cfg.SeparateFrontend,
			"ssl_enabled":        cfg.SSLEnable,
			"rate_limit_enabled": cfg.RateLimitOn,
			"web_port":           cfg.WebPort,
			"public_port":        pubPort,
			"public_url":         pubURL,
			"db_dialect":         cfg.DBDialect(),
			"cache_backend":      cache.Get().Status()["backend"],
			"system_notice":      strings.TrimSpace(db.Get().GetSetting("system_notice", "")),
		},
	})
}

func (s *Server) handleAdminCertInfo(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	if config.Get().SeparateFrontend {
		writeJSON(w, http.StatusOK, map[string]any{
			"code": 200,
			"data": map[string]any{
				"status": "nginx_managed", "separate_frontend": true, "is_self_signed": false,
				"issuer": "已开启前后端分离（由前置 Nginx 托管 TLS 证书）", "days_left": 0,
				"cert_path": "Nginx 宿主机维护", "key_path": "Nginx 宿主机维护",
			},
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "data": cert.GetCertInfo()})
}

func (s *Server) handleAdminCertSelfSigned(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	if config.Get().SeparateFrontend {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "前后端分离模式下 TLS 证书由 Nginx 负责，无需容器内自签"})
		return
	}
	if err := cert.GenerateSelfSignedCert(cert.CertPath, cert.KeyPath); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"code": 500, "msg": err.Error()})
		return
	}
	reloadedMsg := ""
	if s.OnCertReload != nil {
		if err := s.OnCertReload(); err == nil {
			reloadedMsg = "并已热加载生效"
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": "已重新生成高兼容性 10 年期自签 TLS 证书" + reloadedMsg})
}

func cacheAdminPayload() map[string]any {
	return map[string]any{
		"status":     cache.Get().DetailedStatus(),
		"config":     config.Get().CacheConfigSummary(),
		"db_dialect": config.Get().DBDialect(),
	}
}

func (s *Server) handleAdminCacheStatus(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "data": cacheAdminPayload()})
}

func resolveAdminRedis(data map[string]any) (urlStr, host string, port int, pwd string, dbIdx int) {
	cfg := config.Get()
	explicitURL := config.NormalizeRedisURL(strField(data, "redis_url"))
	useSaved := boolField(data, "use_saved_url", false)
	clearPwd := boolField(data, "clear_redis_password", false)
	rawPwd := strField(data, "redis_password")
	if rawPwd != "" {
		pwd = rawPwd
	} else if !clearPwd {
		pwd = cfg.RedisPassword
	}
	host = strField(data, "redis_host")
	port = intField(data, "redis_port", 6379)
	dbIdx = intField(data, "redis_db", 0)
	if explicitURL != "" {
		return explicitURL, host, 6379, pwd, 0
	}
	if useSaved && cfg.RedisURL != "" {
		return config.NormalizeRedisURL(cfg.RedisURL), host, 6379, pwd, 0
	}
	if host != "" {
		return config.BuildRedisURL(host, port, pwd, dbIdx), host, port, pwd, dbIdx
	}
	return "", host, port, pwd, dbIdx
}

func (s *Server) handleAdminCacheTest(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	rurl, _, port, _, dbIdx := resolveAdminRedis(data)
	if rurl == "" {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "请填写 Redis 主机地址或完整连接 URL"})
		return
	}
	if port < 1 || port > 65535 || dbIdx < 0 || dbIdx > 15 {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "Redis 端口或 DB 索引范围无效"})
		return
	}
	ok, msg := cache.TestRedisConnection(rurl)
	code := 200
	if !ok {
		code = 400
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": code, "msg": msg})
}

func (s *Server) handleAdminCacheSave(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	mode := strings.ToLower(orDef(strField(data, "cache_mode"), "sql_cache"))
	if mode != "redis" && mode != "sql_cache" {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "仅支持 redis 或 sql_cache"})
		return
	}
	prefix := config.NormalizeRedisKeyPrefix(orDef(strField(data, "redis_key_prefix"), "xray_hub:"))
	timeout := floatField(data, "redis_timeout", 1.5)
	if timeout < 0.3 {
		timeout = 0.3
	} else if timeout > 15.0 {
		timeout = 15.0
	}
	cooldown := intField(data, "redis_cooldown_seconds", 30)
	if cooldown < 5 {
		cooldown = 5
	} else if cooldown > 600 {
		cooldown = 600
	}
	rurl, host, port, pwd, dbIdx := resolveAdminRedis(data)
	cfg := config.Get()
	if mode == "redis" {
		if rurl == "" {
			writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "启用 Redis 前请填写 Redis 主机地址或完整连接 URL"})
			return
		}
		ok, msg := cache.TestRedisConnection(rurl)
		if !ok {
			writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "连通性校验未通过：" + msg})
			return
		}
		savedURL := config.NormalizeRedisURL(strField(data, "redis_url"))
		if savedURL == "" && boolField(data, "use_saved_url", false) {
			savedURL = config.NormalizeRedisURL(cfg.RedisURL)
		}
		if err := cfg.SaveHubConfig(map[string]any{
			"cache_mode": "redis", "redis_url": savedURL,
			"redis_host": func() string { if savedURL != "" { return "" }; return host }(),
			"redis_port": port, "redis_password": func() string { if savedURL != "" { return "" }; return pwd }(),
			"redis_db": dbIdx, "redis_key_prefix": prefix,
			"redis_timeout": timeout, "redis_cooldown_seconds": cooldown,
		}); err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"code": 500, "msg": "持久化保存 hub_config.json 失败：" + err.Error()})
			return
		}
		cache.Get().ResetClient()
		cache.Get().DeletePrefix("setting:")
		db.Get().InvalidateNodesCache()
		db.Get().InvalidateUsersCache()
		writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": "已热切换为 Redis 缓存引擎！" + msg, "data": cacheAdminPayload()})
		return
	}
	patch := map[string]any{
		"cache_mode": "sql_cache", "redis_key_prefix": prefix,
		"redis_timeout": timeout, "redis_cooldown_seconds": cooldown,
	}
	if host != "" {
		patch["redis_host"] = host
	}
	if port >= 1 && port <= 65535 {
		patch["redis_port"] = port
	}
	if dbIdx >= 0 && dbIdx <= 15 {
		patch["redis_db"] = dbIdx
	}
	if boolField(data, "clear_redis_password", false) {
		patch["redis_password"] = ""
		patch["redis_url"] = ""
	} else if strField(data, "redis_password") != "" {
		patch["redis_password"] = strField(data, "redis_password")
	}
	if err := cfg.SaveHubConfig(patch); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"code": 500, "msg": "持久化保存 hub_config.json 失败：" + err.Error()})
		return
	}
	cache.Get().ResetClient()
	cache.Get().DeletePrefix("setting:")
	db.Get().InvalidateNodesCache()
	db.Get().InvalidateUsersCache()
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": "已热切换回内置 SQL Cache（kv_cache）！", "data": cacheAdminPayload()})
}

func (s *Server) handleAdminCacheFlush(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	del := cache.Get().DeletePrefix("setting:")
	db.Get().InvalidateNodesCache()
	db.Get().InvalidateUsersCache()
	cleaned := cache.Get().CleanupExpiredSQL()
	writeJSON(w, http.StatusOK, map[string]any{
		"code": 200,
		"msg":  fmt.Sprintf("业务缓存已清理刷新（清除配置缓存 %d 项、清理过期 SQL 缓存 %d 条）", del, cleaned),
		"data": cacheAdminPayload(),
	})
}

func (s *Server) handleAdminBackupList(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	cfg := db.Get().GetSettingsBatch(map[string]string{
		"auto_backup_enabled":   "true",
		"backup_interval_hours": "24",
		"backup_max_count":      "7",
		"last_backup_time":      "尚未执行",
	})
	iv, _ := strconv.Atoi(orDef(cfg["backup_interval_hours"], "24"))
	mc, _ := strconv.Atoi(orDef(cfg["backup_max_count"], "7"))
	writeJSON(w, http.StatusOK, map[string]any{
		"code": 200,
		"data": map[string]any{
			"backups":               backup.List(),
			"auto_backup_enabled":   cfg["auto_backup_enabled"] == "true",
			"backup_interval_hours": iv,
			"backup_max_count":      mc,
			"last_backup_time":      cfg["last_backup_time"],
		},
	})
}

func (s *Server) handleAdminBackupCreate(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	maxKeep, _ := strconv.Atoi(orDef(db.Get().GetSetting("backup_max_count", "7"), "7"))
	ok, msg, info := backup.Create("manual")
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"code": 500, "msg": msg})
		return
	}
	pruned := backup.Prune(maxKeep)
	db.Get().SetSetting("last_backup_time", time.Now().Format("2006-01-02 15:04:05"))
	retMsg := fmt.Sprintf("热备份创建成功: %s (%s)", info.Filename, info.SizeHuman)
	if pruned > 0 {
		retMsg += fmt.Sprintf("，已轮替清理 %d 份历史快照", pruned)
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": retMsg, "data": info})
}

func (s *Server) handleAdminBackupRestore(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	fn := strField(data, "filename")
	if fn == "" {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "请指定要恢复的备份文件名"})
		return
	}
	ok, msg := backup.Restore(fn)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"code": 500, "msg": msg})
		return
	}
	cache.Get().DeletePrefix("setting:")
	common.InvalidateAdminAuthCache()
	db.Get().InvalidateNodesCache()
	db.Get().InvalidateUsersCache()
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": msg})
}

func (s *Server) handleAdminBackupDelete(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	ok, msg := backup.Delete(strField(data, "filename"))
	code := 200
	if !ok {
		code = 500
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": code, "msg": msg})
}

func (s *Server) handleAdminBackupDownload(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if !common.CheckAdmin(r, q.Get("admin_user"), q.Get("admin_pwd")) {
		writeJSON(w, http.StatusForbidden, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	fn := strings.TrimSpace(q.Get("filename"))
	target, err := backup.SafePath(fn)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "非法文件名"})
		return
	}
	if _, err := os.Stat(target); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"code": 404, "msg": "备份文件不存在"})
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fn))
	http.ServeFile(w, r, target)
}

func (s *Server) handleAdminBackupUpload(w http.ResponseWriter, r *http.Request) {
	const maxUploadBytes int64 = 128 << 20
	const maxJSONBackupBytes int64 = 32 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "解析上传表单失败或文件超过 128MB 上限"})
		return
	}
	if !common.CheckAdmin(r, r.FormValue("admin_user"), r.FormValue("admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "未检测到上传文件"})
		return
	}
	defer file.Close()
	low := strings.ToLower(strings.TrimSpace(header.Filename))
	ext := ""
	switch {
	case strings.HasSuffix(low, ".db"), strings.HasSuffix(low, ".sqlite"):
		ext = "db"
	case strings.HasSuffix(low, ".json"):
		ext = "json"
	default:
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "仅支持上传 .db/.sqlite 或 .json 备份文件"})
		return
	}
	backup.EnsureDir()
	safeName := fmt.Sprintf("xray_backup_%s_uploaded.%s", time.Now().Format("20060102_150405"), ext)
	dest := filepath.Join(backup.Dir(), safeName)
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"code": 500, "msg": err.Error()})
		return
	}
	copyLimit := maxUploadBytes
	if ext == "json" {
		copyLimit = maxJSONBackupBytes
	}
	written, err := io.Copy(out, io.LimitReader(file, copyLimit+1))
	if err != nil {
		_ = out.Close()
		_ = os.Remove(dest)
		writeJSON(w, http.StatusOK, map[string]any{"code": 500, "msg": err.Error()})
		return
	}
	_ = out.Close()
	if written > copyLimit {
		_ = os.Remove(dest)
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": fmt.Sprintf("上传文件超过允许大小限制 (%dMB)", copyLimit>>20)})
		return
	}
	if ext == "db" {
		if err := backup.CheckSQLiteFile(dest); err != nil {
			_ = os.Remove(dest)
			writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "上传的文件非合法 SQLite 数据库文件"})
			return
		}
	} else {
		raw, err := os.ReadFile(dest)
		var p struct {
			Tables map[string]json.RawMessage `json:"tables"`
		}
		if err != nil || json.Unmarshal(raw, &p) != nil || len(p.Tables) == 0 {
			_ = os.Remove(dest)
			writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "上传的 JSON 快照结构无效（缺少 tables 数据段）"})
			return
		}
	}
	maxKeep, _ := strconv.Atoi(orDef(db.Get().GetSetting("backup_max_count", "7"), "7"))
	backup.Prune(maxKeep)
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": "外部备份文件已成功导入: " + safeName})
}

func (s *Server) handleAdminSettingsGet(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if !common.CheckAdmin(r, q.Get("admin_user"), q.Get("admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	cfg := db.Get().GetSettingsBatch(map[string]string{
		"smtp_host": "", "smtp_port": "465", "smtp_user": "", "smtp_pass": "",
		"smtp_sender": "Xray 节点运营中心", "smtp_ssl": "true",
		"task_notify_enable": "true", "task_interval_hours": "12",
		"task_traffic_threshold": "80", "task_expire_days": "3", "task_last_run": "尚未执行",
		"faka_api_enable": "true", "faka_api_token": config.Get().FakaAPIToken,
		"system_notice": "", "reg_traffic_mb": "1024", "reg_expire_days": "1",
		"referral_enabled": "true", "referral_inviter_traffic_gb": "10",
		"referral_inviter_days": "30", "referral_invitee_traffic_gb": "5",
		"referral_invitee_days": "30", "referral_max_per_user": "50",
		"auto_backup_enabled": "true", "backup_interval_hours": "24",
		"backup_max_count": "7", "last_backup_time": "尚未执行",
	})
	hasPass := strings.TrimSpace(cfg["smtp_pass"]) != ""
	isSMTP := strings.TrimSpace(cfg["smtp_host"]) != "" && strings.TrimSpace(cfg["smtp_user"]) != "" && hasPass
	writeJSON(w, http.StatusOK, map[string]any{
		"code": 200,
		"data": map[string]any{
			"smtp_host": cfg["smtp_host"], "smtp_port": cfg["smtp_port"], "smtp_user": cfg["smtp_user"],
			"has_smtp_pass": hasPass, "is_smtp_configured": isSMTP,
			"smtp_sender": cfg["smtp_sender"], "smtp_ssl": cfg["smtp_ssl"],
			"task_notify_enable": cfg["task_notify_enable"], "task_interval_hours": cfg["task_interval_hours"],
			"task_traffic_threshold": cfg["task_traffic_threshold"], "task_expire_days": cfg["task_expire_days"],
			"task_last_run": cfg["task_last_run"], "faka_api_enable": cfg["faka_api_enable"],
			"faka_api_token": cfg["faka_api_token"], "system_notice": strings.TrimSpace(cfg["system_notice"]),
			"reg_traffic_mb": cfg["reg_traffic_mb"], "reg_expire_days": cfg["reg_expire_days"],
			"referral_enabled": cfg["referral_enabled"], "referral_inviter_traffic_gb": cfg["referral_inviter_traffic_gb"],
			"referral_inviter_days": cfg["referral_inviter_days"], "referral_invitee_traffic_gb": cfg["referral_invitee_traffic_gb"],
			"referral_invitee_days": cfg["referral_invitee_days"], "referral_max_per_user": cfg["referral_max_per_user"],
			"auto_backup_enabled": cfg["auto_backup_enabled"], "backup_interval_hours": cfg["backup_interval_hours"],
			"backup_max_count": cfg["backup_max_count"], "last_backup_time": cfg["last_backup_time"],
		},
	})
}

func (s *Server) handleAdminSettingsPost(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	updates := map[string]string{}
	if np := strField(data, "smtp_pass"); np != "" {
		updates["smtp_pass"] = np
	}
	keys := []string{
		"smtp_host", "smtp_port", "smtp_user", "smtp_sender", "smtp_ssl",
		"task_notify_enable", "task_interval_hours", "task_traffic_threshold", "task_expire_days",
		"faka_api_enable", "faka_api_token", "system_notice", "reg_traffic_mb", "reg_expire_days",
		"referral_enabled", "referral_inviter_traffic_gb", "referral_inviter_days",
		"referral_invitee_traffic_gb", "referral_invitee_days", "referral_max_per_user",
		"auto_backup_enabled", "backup_interval_hours", "backup_max_count",
	}
	for _, k := range keys {
		if _, ok := data[k]; ok {
			updates[k] = strField(data, k)
		}
	}
	if len(updates) > 0 {
		_ = db.Get().SetSettingsBatch(updates)
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": "系统运维与数据库备份配置已成功保存"})
}

func (s *Server) handleAdminTestEmail(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	ok, msg := notify.SendSMTPEmail(strField(data, "test_to"), "【测试邮件】Xray 邮件服务器通信正常", "<p>恭喜！SMTP 发信服务器工作正常。</p>")
	if ok {
		writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": "测试邮件已成功投递！"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 500, "msg": msg})
}

func (s *Server) handleAdminTasksTrigger(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	tSent, eSent, desc := scheduler.RunScheduledCheck(true)
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": desc, "data": map[string]any{"traffic_sent": tSent, "expire_sent": eSent}})
}
