package server

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"wimotek/hub-go/internal/common"
	"wimotek/hub-go/internal/config"
	"wimotek/hub-go/internal/db"
	"wimotek/hub-go/internal/models"
	"wimotek/hub-go/internal/security"
)

type Server struct {
	mux          *http.ServeMux
	webFS        fs.FS
	OnCertReload func() error
}

func New(webFS fs.FS) *Server {
	s := &Server{
		mux:   http.NewServeMux(),
		webFS: webFS,
	}
	s.registerRoutes()
	return s
}

var gzipWriterPool = sync.Pool{
	New: func() any {
		gw, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed)
		return gw
	},
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gz      *gzip.Writer
	decided bool
	useGzip bool
}

func (g *gzipResponseWriter) decide() {
	if g.decided {
		return
	}
	g.decided = true
	h := g.ResponseWriter.Header()
	if h.Get("Content-Encoding") != "" {
		return
	}
	ct := strings.ToLower(h.Get("Content-Type"))
	if strings.Contains(ct, "application/json") || strings.HasPrefix(ct, "text/plain") || strings.Contains(ct, "image/svg+xml") {
		g.useGzip = true
		h.Del("Content-Length")
		h.Set("Content-Encoding", "gzip")
		h.Add("Vary", "Accept-Encoding")
		gw := gzipWriterPool.Get().(*gzip.Writer)
		gw.Reset(g.ResponseWriter)
		g.gz = gw
	}
}

func (g *gzipResponseWriter) WriteHeader(statusCode int) {
	if statusCode != http.StatusNoContent && statusCode != http.StatusNotModified {
		g.decide()
	} else {
		g.decided = true
	}
	g.ResponseWriter.WriteHeader(statusCode)
}

func (g *gzipResponseWriter) Write(p []byte) (int, error) {
	g.decide()
	if g.useGzip && g.gz != nil {
		return g.gz.Write(p)
	}
	return g.ResponseWriter.Write(p)
}

func (g *gzipResponseWriter) Close() {
	if g.gz != nil {
		_ = g.gz.Close()
		gzipWriterPool.Put(g.gz)
		g.gz = nil
	}
}

func shouldSkipGzip(r *http.Request) bool {
	if r.Method == http.MethodHead {
		return true
	}
	if !strings.Contains(strings.ToLower(r.Header.Get("Accept-Encoding")), "gzip") {
		return true
	}
	if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return true
	}
	p := r.URL.Path
	return strings.HasPrefix(p, "/api/tunnel/") ||
		strings.Contains(p, "/download") ||
		p == "/api/qrcode"
}

func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("[HTTP] panic recovered on %s %s: %v", r.Method, r.URL.Path, rec)
				if strings.HasPrefix(r.URL.Path, "/api/") {
					writeJSON(w, http.StatusInternalServerError, map[string]any{"code": 500, "msg": "服务内部异常，请稍后重试"})
				} else {
					http.Error(w, "Internal Server Error", http.StatusInternalServerError)
				}
			}
		}()

		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "geolocation=(), microphone=(), camera=()")
		if r.TLS != nil {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}

		p := r.URL.Path
		if strings.HasPrefix(p, "/api/") {
			h.Set("Cache-Control", "private, no-store, max-age=0")
			h.Set("CDN-Cache-Control", "no-store")
			h.Set("Cloudflare-CDN-Cache-Control", "no-store")
			if !shouldSkipGzip(r) {
				gw := &gzipResponseWriter{ResponseWriter: w}
				defer gw.Close()
				s.mux.ServeHTTP(gw, r)
				return
			}
		}
		s.mux.ServeHTTP(w, r)
	})
}

func (s *Server) registerRoutes() {
	// Health, QR, Subscription
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("GET /api/qrcode", s.withRateLimit("qrcode_ip", 60, 60, "二维码生成请求过于频繁，请稍后再试", s.handleQRCode))
	s.mux.HandleFunc("GET /api/sub", s.withRateLimit("sub_ip", 60, 60, "订阅拉取过于频繁，请稍后再试", s.handleSub))

	// Auth
	s.mux.HandleFunc("GET /api/auth/captcha", s.withRateLimit("captcha", 30, 60, "验证码刷新过于频繁，请稍后再试", s.handleCaptcha))
	s.mux.HandleFunc("POST /api/login", s.withRateLimit("login", 20, 60, "登录请求过于频繁，请 1 分钟后再试", s.handleLogin))
	s.mux.HandleFunc("POST /api/auth/send_register_code", s.handleSendRegisterCode)
	s.mux.HandleFunc("POST /api/register", s.withRateLimit("register_ip", 10, 300, "注册提交过于频繁，请 5 分钟后再试", s.handleRegister))
	s.mux.HandleFunc("POST /api/auth/send_reset_code", s.handleSendResetCode)
	s.mux.HandleFunc("POST /api/auth/reset_password", s.withRateLimit("reset_pwd_ip", 10, 300, "密码重置提交过于频繁，请 5 分钟后再试", s.handleResetPassword))

	// Setup
	s.mux.HandleFunc("GET /api/setup/status", s.handleSetupStatus)
	s.mux.HandleFunc("POST /api/setup/test_db", s.withRateLimit("setup_test_db", 20, 60, "数据库连通测试过于频繁，请稍后再试", s.handleSetupTestDB))
	s.mux.HandleFunc("POST /api/setup/test_redis", s.withRateLimit("setup_test_redis", 20, 60, "Redis 连通测试过于频繁，请稍后再试", s.handleSetupTestRedis))
	s.mux.HandleFunc("POST /api/setup/complete", s.withRateLimit("setup_complete", 10, 60, "提交过于频繁，请稍后再试", s.handleSetupComplete))

	// System & Settings & Cache & Cert & Backup
	s.mux.HandleFunc("GET /api/system/info", s.handleSystemInfo)
	s.mux.HandleFunc("POST /api/admin/cert/info", s.handleAdminCertInfo)
	s.mux.HandleFunc("POST /api/admin/cert/self_signed", s.handleAdminCertSelfSigned)
	s.mux.HandleFunc("POST /api/admin/cache/status", s.handleAdminCacheStatus)
	s.mux.HandleFunc("POST /api/admin/cache/test", s.handleAdminCacheTest)
	s.mux.HandleFunc("POST /api/admin/cache/save", s.handleAdminCacheSave)
	s.mux.HandleFunc("POST /api/admin/cache/flush", s.handleAdminCacheFlush)
	s.mux.HandleFunc("POST /api/admin/backup/list", s.handleAdminBackupList)
	s.mux.HandleFunc("POST /api/admin/backup/create", s.handleAdminBackupCreate)
	s.mux.HandleFunc("POST /api/admin/backup/restore", s.handleAdminBackupRestore)
	s.mux.HandleFunc("POST /api/admin/backup/delete", s.handleAdminBackupDelete)
	s.mux.HandleFunc("GET /api/admin/backup/download", s.handleAdminBackupDownload)
	s.mux.HandleFunc("POST /api/admin/backup/upload", s.handleAdminBackupUpload)
	s.mux.HandleFunc("GET /api/admin/settings", s.handleAdminSettingsGet)
	s.mux.HandleFunc("POST /api/admin/settings", s.handleAdminSettingsPost)
	s.mux.HandleFunc("POST /api/admin/test_email", s.handleAdminTestEmail)
	s.mux.HandleFunc("POST /api/admin/tasks/trigger", s.handleAdminTasksTrigger)

	// User & Recharge
	s.mux.HandleFunc("POST /api/user/refresh_info", s.withRateLimit("refresh_info_ip", 60, 60, "状态刷新过于频繁，请稍后再试", s.handleUserRefreshInfo))
	s.mux.HandleFunc("POST /api/user/reset_uuid", s.withRateLimit("reset_uuid_ip", 10, 300, "重置 UUID 操作过于频繁，请 5 分钟后再试", s.handleUserResetUUID))
	s.mux.HandleFunc("POST /api/user/send_change_email_code", s.handleUserSendChangeEmailCode)
	s.mux.HandleFunc("POST /api/user/change_email", s.withRateLimit("chg_email_ip", 10, 300, "更换邮箱请求过于频繁，请 5 分钟后再试", s.handleUserChangeEmail))
	s.mux.HandleFunc("POST /api/user/change_password", s.withRateLimit("chg_pwd_ip", 10, 300, "修改密码请求过于频繁，请 5 分钟后再试", s.handleUserChangePassword))
	s.mux.HandleFunc("POST /api/user/notify_settings", s.handleUserNotifySettings)
	s.mux.HandleFunc("POST /api/user/test_notify", s.withRateLimit("test_notify_ip", 5, 300, "测试通知触发过于频繁，请 5 分钟后再试", s.handleUserTestNotify))
	s.mux.HandleFunc("GET /api/user/download_client", s.withRateLimit("dl_client_ip", 8, 300, "客户端打包下载过于频繁，请 5 分钟后再试", s.handleDownloadClient))
	s.mux.HandleFunc("GET /api/user/download_apk", s.withRateLimit("dl_apk_ip", 10, 300, "APK 下载请求过于频繁，请 5 分钟后再试", s.handleDownloadAPK))
	s.mux.HandleFunc("POST /api/recharge", s.withRateLimit("recharge_ip", 15, 300, "卡密核销请求过于频繁，请 5 分钟后再试", s.handleRecharge))
	s.mux.HandleFunc("POST /api/user/audit_center", s.withRateLimit("user_audit_ip", 60, 60, "审计记录查询过于频繁，请稍后再试", s.handleUserAuditCenter))

	// Cards & Faka
	s.mux.HandleFunc("POST /api/admin/cards/generate", s.handleAdminCardsGenerate)
	s.mux.HandleFunc("POST /api/admin/cards/export_unused", s.handleAdminCardsExport)
	s.mux.HandleFunc("POST /api/admin/cards/delete", s.handleAdminCardsDelete)
	s.mux.HandleFunc("GET /api/open/faka_generate", s.withRateLimit("faka_ip", 120, 60, "发卡 API 请求过于频繁，请稍后再试", s.handleFakaGenerate))
	s.mux.HandleFunc("POST /api/open/faka_generate", s.withRateLimit("faka_ip", 120, 60, "发卡 API 请求过于频繁，请稍后再试", s.handleFakaGenerate))

	// Admin
	s.mux.HandleFunc("POST /api/admin/data", s.handleAdminData)
	s.mux.HandleFunc("POST /api/admin/audit/list", s.handleAdminAuditList)
	s.mux.HandleFunc("POST /api/admin/audit/clear", s.handleAdminAuditClear)
	s.mux.HandleFunc("GET /api/admin/cluster/token", s.handleAdminClusterTokenGet)
	s.mux.HandleFunc("POST /api/admin/cluster/token", s.handleAdminClusterTokenPost)
	s.mux.HandleFunc("POST /api/admin/nodes/approve", s.handleAdminNodeApprove)
	s.mux.HandleFunc("POST /api/admin/nodes/save_config", s.handleAdminNodeSaveConfig)
	s.mux.HandleFunc("POST /api/admin/nodes/save_permission", s.handleAdminNodeSavePermission)
	s.mux.HandleFunc("POST /api/admin/nodes/list", s.handleAdminNodesList)
	s.mux.HandleFunc("POST /api/admin/sni/presets", s.handleAdminSNIPresets)
	s.mux.HandleFunc("POST /api/admin/sni/verify", s.handleAdminSNIVerify)
	s.mux.HandleFunc("POST /api/admin/nodes/ping", s.handleAdminNodesPing)
	s.mux.HandleFunc("POST /api/admin/nodes/force_resync", s.handleAdminNodeForceResync)
	s.mux.HandleFunc("POST /api/admin/nodes/revoke_delete", s.handleAdminNodeRevokeDelete)
	s.mux.HandleFunc("POST /api/admin/nodes/reset_key", s.handleAdminNodeResetKey)
	s.mux.HandleFunc("POST /api/admin/users/edit", s.handleAdminUserEdit)
	s.mux.HandleFunc("POST /api/admin/users/add_traffic", s.handleAdminUserAddTraffic)
	s.mux.HandleFunc("POST /api/admin/users/reset_uuid", s.handleAdminUserResetUUID)
	s.mux.HandleFunc("POST /api/admin/users/reset_password", s.handleAdminUserResetPassword)
	s.mux.HandleFunc("POST /api/admin/users/status", s.handleAdminUserStatus)
	s.mux.HandleFunc("POST /api/admin/users/delete", s.handleAdminUserDelete)
	s.mux.HandleFunc("POST /api/admin/notify/send", s.handleAdminNotifySend)

	// Node & Edge Agent & Gateway
	s.mux.HandleFunc("GET /api/node/challenge", s.withRateLimit("node_chal_ip", 300, 60, "节点挑战请求过于频繁，请稍后再试", s.handleNodeChallenge))
	s.mux.HandleFunc("POST /api/node/challenge", s.withRateLimit("node_chal_ip", 300, 60, "节点挑战请求过于频繁，请稍后再试", s.handleNodeChallenge))
	s.mux.HandleFunc("POST /api/node/heartbeat", s.withRateLimit("node_hb_ip", 300, 60, "节点心跳请求过于频繁，已触发限流保护", s.handleNodeHeartbeat))
	s.mux.HandleFunc("GET /api/node/sync", s.withRateLimit("node_sync_ip", 300, 60, "节点同步请求过于频繁，已触发限流保护", s.handleNodeSync))
	s.mux.HandleFunc("POST /api/node/traffic", s.withRateLimit("node_traffic_ip", 300, 60, "流量上报请求过于频繁，已触发限流保护", s.handleNodeTraffic))
	s.mux.HandleFunc("POST /api/v1/gateway/session", s.withRateLimit("gateway_sess_ip", 60, 60, "网关会话请求过于频繁，请稍后再试", s.handleGatewaySession))
	s.mux.HandleFunc("POST /api/node/edge_agent/issue_token", s.withRateLimit("edge_token_ip", 30, 60, "令牌签发请求过于频繁，请稍后再试", s.handleEdgeIssueToken))
	s.mux.HandleFunc("GET /api/node/edge_agent/audit_logs", s.handleEdgeAuditLogs)
	s.mux.HandleFunc("POST /api/node/edge_agent/clean_audit", s.handleEdgeCleanAudit)
	s.mux.HandleFunc("POST /api/node/edge_agent/probe_network", s.withRateLimit("edge_probe_ip", 20, 60, "网络拨测过于频繁，请稍后再试", s.handleEdgeProbeNetwork))

	// MCP
	s.mux.HandleFunc("POST /api/mcp", s.withRateLimit("mcp_ip", 120, 60, "MCP 请求过于频繁，请稍后再试", s.handleMCPEndpoint))
	s.mux.HandleFunc("GET /api/mcp", s.withRateLimit("mcp_ip", 120, 60, "MCP 请求过于频繁，请稍后再试", s.handleMCPEndpoint))
	s.mux.HandleFunc("DELETE /api/mcp", s.withRateLimit("mcp_ip", 120, 60, "MCP 请求过于频繁，请稍后再试", s.handleMCPEndpoint))
	s.mux.HandleFunc("POST /api/admin/mcp/config", s.handleAdminMCPConfig)
	s.mux.HandleFunc("POST /api/admin/mcp/save", s.handleAdminMCPSave)
	s.mux.HandleFunc("POST /api/admin/mcp/rotate_token", s.handleAdminMCPRotateToken)

	// Static & SPA catch-all
	s.mux.HandleFunc("/", s.handleStaticOrSPA)
}

func (s *Server) withRateLimit(scope string, limit, windowSec int, msg string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if config.Get().RateLimitOn {
			ip := security.GetClientIP(r)
			if banned, wait, reason := security.CheckIPBan(ip); banned {
				writeRateLimit(w, fmt.Sprintf("安全拦截（%s），该 IP 已被临时限制访问，请 %d 秒后再试", reason, wait), wait, limit, 0)
				return
			}
			allowed, _, rem := security.ConsumeRateLimit(scope, ip, limit, windowSec, true)
			if !allowed {
				writeRateLimit(w, msg, windowSec, limit, rem)
				return
			}
		}
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeRateLimit(w http.ResponseWriter, msg string, retryAfter, limit, remaining int) {
	if retryAfter < 1 {
		retryAfter = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
	if limit > 0 {
		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(limit))
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(time.Now().Unix()+int64(retryAfter), 10))
	}
	writeJSON(w, http.StatusTooManyRequests, map[string]any{"code": 429, "msg": msg, "retry_after": retryAfter})
}

func decodeJSON(r *http.Request) map[string]any {
	m := map[string]any{}
	if r.Body == nil {
		return m
	}
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20))
	_ = dec.Decode(&m)
	return m
}

func strField(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func intField(m map[string]any, key string, def int) int {
	v, ok := m[key]
	if !ok || v == nil {
		return def
	}
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		if err == nil {
			return n
		}
	case bool:
		if x {
			return 1
		}
		return 0
	}
	return def
}

func floatField(m map[string]any, key string, def float64) float64 {
	v, ok := m[key]
	if !ok || v == nil {
		return def
	}
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err == nil {
			return f
		}
	}
	return def
}

func boolField(m map[string]any, key string, def bool) bool {
	v, ok := m[key]
	if !ok || v == nil {
		return def
	}
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		l := strings.ToLower(strings.TrimSpace(x))
		if l == "1" || l == "true" || l == "yes" || l == "on" {
			return true
		}
		if l == "0" || l == "false" || l == "no" || l == "off" {
			return false
		}
	}
	return def
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("OK"))
}

func (s *Server) handleQRCode(w http.ResponseWriter, r *http.Request) {
	text := strings.TrimSpace(r.URL.Query().Get("text"))
	if text == "" || len(text) > 2048 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	qr, err := qrcode.New(text, qrcode.Medium)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	bm := qr.Bitmap()
	size := len(bm)
	const scale = 6
	dim := size * scale
	var buf bytes.Buffer
	fmt.Fprintf(&buf, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" shape-rendering="crispEdges">`, dim, dim, dim, dim)
	fmt.Fprintf(&buf, `<rect width="%d" height="%d" fill="#ffffff"/>`, dim, dim)
	buf.WriteString(`<path fill="#000000" d="`)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			if bm[y][x] {
				fmt.Fprintf(&buf, "M%d,%dh%dv%dh-%dz", x*scale, y*scale, scale, scale, scale)
			}
		}
	}
	buf.WriteString(`"/></svg>`)
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) handleSub(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	forcedSNI := strings.TrimSpace(r.URL.Query().Get("sni"))
	if token == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	d := db.Get().DB()
	if d == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	row := d.QueryRow("SELECT "+db.UserSelectCols+" FROM users WHERE uuid = ? AND status = 1 LIMIT 1", token)
	u, err := db.ScanUser(row)
	if err != nil {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	allNodes := db.Get().GetCachedNodes()
	nowTS := float64(time.Now().UnixNano()) / 1e9
	nowStr := time.Now().Format("2006-01-02 15:04:05")

	var allowed []models.Node
	if common.IsUserQuotaAndTimeValid(u, nowStr) {
		for _, n := range allNodes {
			ok, _, _ := common.EvaluateNodeSubHealth(n, nowTS)
			if ok && common.IsUserAllowedForNode(u, n) {
				allowed = append(allowed, n)
			}
		}
	}

	hubHost, hubPort, _ := common.ResolvePublicEndpoint(r)
	var links []string
	for _, n := range allowed {
		if len(n.PBK) == 43 {
			chosenSNI := common.PickNodeSNI(n, forcedSNI)
			links = append(links, common.BuildNodeLink(u.UUID, n, n.Name, chosenSNI, hubHost, hubPort))
			if hy2 := common.BuildHy2Link(u.UUID, n, n.Name); hy2 != "" {
				links = append(links, hy2)
			}
		}
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(strings.Join(links, "\n")))
	expireUnix := common.ExpireDateToUnix(u.ExpireDate)
	var totalBytes int64
	if u.TrafficLimitMB > 0 {
		totalBytes = u.TrafficLimitMB * 1024 * 1024
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Subscription-Userinfo", fmt.Sprintf("upload=0; download=%d; total=%d; expire=%d",
		int64(u.UsedMB*1024*1024), totalBytes, expireUnix))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(encoded))
}

func (s *Server) handleStaticOrSPA(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	if strings.HasPrefix(p, "/api/") {
		writeJSON(w, http.StatusNotFound, map[string]any{"code": 404, "msg": "Not Found"})
		return
	}
	if config.Get().SeparateFrontend {
		if p == "/" {
			writeJSON(w, http.StatusOK, map[string]any{
				"code":              200,
				"msg":               "Xray-Web Go Hub API Running (Frontend static assets & TLS offloaded to Nginx)",
				"separate_frontend": true,
				"health":            "/healthz",
			})
			return
		}
		writeJSON(w, http.StatusNotFound, map[string]any{"code": 404, "msg": "Not Found"})
		return
	}
	if s.webFS == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"code": 404, "msg": "Embedded frontend not available"})
		return
	}
	clean := strings.TrimPrefix(path.Clean("/"+p), "/")
	if clean == "" {
		clean = "index.html"
	}
	if strings.Contains(clean, "..") || strings.HasSuffix(clean, ".gz") {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if !s.tryServeEmbed(w, r, clean, clean == "index.html") {
		if strings.HasPrefix(p, "/assets/") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if !s.tryServeEmbed(w, r, "index.html", true) {
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

func (s *Server) tryServeEmbed(w http.ResponseWriter, r *http.Request, name string, isHTML bool) bool {
	if fi, err := fs.Stat(s.webFS, name); err != nil || fi.IsDir() {
		return false
	}
	ct := mime.TypeByExtension(path.Ext(name))
	if ct == "" {
		if isHTML {
			ct = "text/html; charset=utf-8"
		} else {
			ct = "application/octet-stream"
		}
	}
	if strings.HasPrefix(ct, "text/html") && !strings.Contains(ct, "charset=") {
		ct += "; charset=utf-8"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Add("Vary", "Accept-Encoding")
	if isHTML {
		w.Header().Set("Cache-Control", "private, no-cache, no-store, must-revalidate, max-age=0")
		w.Header().Set("CDN-Cache-Control", "no-store")
		w.Header().Set("Cloudflare-CDN-Cache-Control", "no-store")
		w.Header().Set("Pragma", "no-cache")
		w.Header().Set("Expires", "0")
	} else if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=2592000, immutable")
	}

	if strings.Contains(strings.ToLower(r.Header.Get("Accept-Encoding")), "gzip") {
		if gzData, err := fs.ReadFile(s.webFS, name+".gz"); err == nil {
			w.Header().Set("Content-Encoding", "gzip")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(gzData)
			return true
		}
	}
	data, err := fs.ReadFile(s.webFS, name)
	if err != nil {
		return false
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
	return true
}

func buildUserNodesPayload(r *http.Request, u models.User) (string, []map[string]any) {
	hubHost, hubPort, hostPrefix := common.ResolvePublicEndpoint(r)
	subURL := fmt.Sprintf("%s/api/sub?token=%s", hostPrefix, u.UUID)
	allNodes := db.Get().GetCachedNodes()
	nowTS := float64(time.Now().UnixNano()) / 1e9
	nowStr := time.Now().Format("2006-01-02 15:04:05")
	nodesData := []map[string]any{}
	if !common.IsUserQuotaAndTimeValid(u, nowStr) {
		return subURL, nodesData
	}
	for _, n := range allNodes {
		ok, _, _ := common.EvaluateNodeSubHealth(n, nowTS)
		if !ok || !common.IsUserAllowedForNode(u, n) || len(n.PBK) != 43 {
			continue
		}
		snis := common.GetNodeSNIs(n)
		selSNI := common.PickNodeSNI(n, "")
		link := common.BuildNodeLink(u.UUID, n, n.Name, selSNI, hubHost, hubPort)
		hy2 := common.BuildHy2Link(u.UUID, n, n.Name)
		core := n.CoreType
		if core == "" {
			core = "xray"
		}
		nodesData = append(nodesData, map[string]any{
			"id": n.ID, "name": n.Name, "ip": n.IP, "port": n.Port,
			"pbk": n.PBK, "sid": n.SID, "server_names": snis, "selected_sni": selSNI,
			"link": link, "core_type": core, "hy2_enabled": n.Hy2Enabled,
			"hy2_port": n.Hy2Port, "hy2_sni": n.Hy2SNI, "hy2_mport": n.Hy2Mport, "hy2_link": hy2,
		})
	}
	return subURL, nodesData
}
