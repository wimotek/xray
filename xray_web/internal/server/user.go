package server

import (
	"fmt"
	"html"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"wimotek/hub-go/internal/cache"
	"wimotek/hub-go/internal/common"
	"wimotek/hub-go/internal/config"
	"wimotek/hub-go/internal/db"
	"wimotek/hub-go/internal/models"
	"wimotek/hub-go/internal/notify"
	"wimotek/hub-go/internal/security"
)

var (
	cardSplitRe    = regexp.MustCompile(`[\r\n,;\s]+`)
	safeFileUserRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
)

func extractUserToken(r *http.Request, data map[string]any) string {
	if hdr := strings.TrimSpace(r.Header.Get("X-User-Token")); hdr != "" {
		return hdr
	}
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(auth, "Bearer ") {
		if tok := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer ")); tok != "" {
			return tok
		}
	}
	if data != nil {
		if tok := strField(data, "user_token"); tok != "" {
			return tok
		}
	}
	return strings.TrimSpace(r.URL.Query().Get("token"))
}

// verifyUserAuth authenticates user-scoped requests via signed user_token (preferred)
// or fallback account password (to transparently upgrade legacy localStorage sessions).
func verifyUserAuth(r *http.Request, data map[string]any, username string) (models.User, int, string) {
	if strings.TrimSpace(username) == "" {
		return models.User{}, http.StatusBadRequest, "缺少用户名参数"
	}
	d := db.Get().DB()
	if d == nil {
		return models.User{}, http.StatusServiceUnavailable, "数据库未就绪"
	}
	row := d.QueryRow("SELECT "+db.UserSelectCols+" FROM users WHERE username = ? OR email = ? LIMIT 1", username, username)
	u, err := db.ScanUser(row)
	if err != nil {
		return models.User{}, http.StatusUnauthorized, "登录状态无效，请重新登录"
	}
	if u.Status == 0 {
		return models.User{}, http.StatusForbidden, "该账号已被管理员封禁停用"
	}
	tok := extractUserToken(r, data)
	if tok != "" && common.VerifyUserToken(tok, u.Username, u.PasswordHash) {
		return u, http.StatusOK, ""
	}
	if data != nil {
		if pwd := strField(data, "password"); pwd != "" {
			if matched, needsUpgrade := db.VerifyPwd(pwd, u.PasswordHash); matched {
				if needsUpgrade {
					upgraded := db.HashPwd(pwd)
					if _, uerr := d.Exec("UPDATE users SET password_hash = ? WHERE id = ?", upgraded, u.ID); uerr == nil {
						u.PasswordHash = upgraded
						common.InvalidateAdminAuthCache()
					}
				}
				return u, http.StatusOK, ""
			}
		}
	}
	return models.User{}, http.StatusUnauthorized, "登录状态已失效，请重新登录"
}

func (s *Server) handleUserRefreshInfo(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	username := strField(data, "username")
	u, status, errMsg := verifyUserAuth(r, data, username)
	if status != http.StatusOK {
		writeJSON(w, status, map[string]any{"code": status, "msg": errMsg})
		return
	}
	subURL, nodesData := buildUserNodesPayload(r, u)
	refCode := u.ReferralCode
	if refCode == "" && len(u.UUID) >= 8 {
		refCode = strings.ToUpper(u.UUID[:8])
	}
	resetDay := u.ResetDay
	if resetDay <= 0 {
		resetDay = 1
	}
	notifyType := u.NotifyType
	if notifyType == "" {
		notifyType = "email"
	}
	isOverQuota, isExpired, effectiveStatus := common.ComputeUserEffectiveStatus(u, time.Now().Format("2006-01-02 15:04:05"))
	writeJSON(w, http.StatusOK, map[string]any{
		"code":       200,
		"user_token": common.IssueUserToken(u.Username, u.PasswordHash),
		"data": map[string]any{
			"username":            u.Username,
			"email":               u.Email,
			"role":                u.Role,
			"uuid":                u.UUID,
			"status":              u.Status,
			"is_over_quota":       isOverQuota,
			"is_expired":          isExpired,
			"effective_status":    effectiveStatus,
			"used_mb":             math.Round(u.UsedMB*100) / 100,
			"limit_mb":            u.TrafficLimitMB,
			"expire_date":         u.ExpireDate,
			"is_monthly":          u.IsMonthly,
			"reset_day":           resetDay,
			"user_group":          u.UserGroup,
			"sub_url":             subURL,
			"nodes":               nodesData,
			"notify_type":         notifyType,
			"serverchan_key":      u.ServerChanKey,
			"referral_code":       refCode,
			"invited_by":          u.InvitedBy,
			"referral_count":      u.ReferralCount,
			"referral_bonus_gb":   u.ReferralBonusGB,
			"referral_bonus_days": u.ReferralBonusDays,
		},
	})
}

func (s *Server) handleUserResetUUID(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	username := strField(data, "username")
	u, status, errMsg := verifyUserAuth(r, data, username)
	if status != http.StatusOK {
		writeJSON(w, status, map[string]any{"code": status, "msg": errMsg})
		return
	}
	d := db.Get().DB()
	newUUID := db.NewUUID()
	if _, err := d.Exec("UPDATE users SET uuid = ? WHERE id = ?", newUUID, u.ID); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"code": 500, "msg": "重置凭证失败"})
		return
	}
	u.UUID = newUUID
	db.Get().InvalidateUsersCache()
	db.Get().AddUserAuditLog(u.Username, "security", "UUID_RESET", "warn", security.GetClientIP(r), sanitizeUA(r), "", "", 0, "", "自助重置节点连接凭证 (UUID)，旧订阅链接已失效")
	subURL, nodesData := buildUserNodesPayload(r, u)
	writeJSON(w, http.StatusOK, map[string]any{
		"code": 200,
		"msg":  "节点凭证 (UUID) 已重置！旧链接已立即失效，请重新导入订阅。",
		"data": map[string]any{
			"uuid":    newUUID,
			"sub_url": subURL,
			"nodes":   nodesData,
		},
	})
}

func (s *Server) handleUserSendChangeEmailCode(w http.ResponseWriter, r *http.Request) {
	ip := security.GetClientIP(r)
	if banned, wait, reason := security.CheckIPBan(ip); banned {
		writeRateLimit(w, fmt.Sprintf("安全拦截（%s），该 IP 已被临时限制访问，请 %d 秒后再试", reason, wait), wait, 0, 0)
		return
	}
	if ok, _, rem := security.ConsumeRateLimit("send_chg_email_ip", ip, 5, 300, true); !ok {
		writeRateLimit(w, "请求过于频繁，请 5 分钟后再试", 300, 5, rem)
		return
	}
	data := decodeJSON(r)
	username := strField(data, "username")
	u, status, errMsg := verifyUserAuth(r, data, username)
	if status != http.StatusOK {
		writeJSON(w, status, map[string]any{"code": status, "msg": errMsg})
		return
	}
	realUser := u.Username
	newEmail := strings.ToLower(strField(data, "new_email"))
	if newEmail == "" || len(newEmail) > 120 || !emailRe.MatchString(newEmail) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "请输入合法有效的新电子邮箱"})
		return
	}
	if ok, wait := security.CheckCooldown("chg_email", realUser+":"+newEmail); !ok {
		writeRateLimit(w, fmt.Sprintf("操作过于频繁，请 %d 秒后再试", wait), wait, 0, 0)
		return
	}
	if ok, _, _ := security.ConsumeRateLimit("send_target_daily", newEmail, 10, 86400, false); !ok {
		writeRateLimit(w, "该邮箱今日接收验证码次数已达上限，请明天再试", 3600, 0, 0)
		return
	}
	if strings.EqualFold(u.Email, newEmail) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "新邮箱不能与当前绑定的旧邮箱相同"})
		return
	}
	d := db.Get().DB()
	var taken int
	_ = d.QueryRow("SELECT COUNT(*) FROM users WHERE email = ? AND username != ?", newEmail, realUser).Scan(&taken)
	if taken > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "该新邮箱已被其他账号绑定使用"})
		return
	}

	code, err := gen6DigitCode()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"code": 500, "msg": "生成安全验证码失败，请稍后重试"})
		return
	}
	security.SetCooldown("chg_email", realUser+":"+newEmail, 60)
	_ = cache.Get().SetJSON("vcode:change_email:"+realUser+":"+newEmail, map[string]string{"code": code}, 600)
	security.ResetRateCounter("otp_fail_chg_email", realUser+":"+newEmail, true)

	body := fmt.Sprintf(`<div style="font-family:sans-serif;background:#0f172a;color:#f8fafc;padding:25px;border-radius:8px;"><h2 style="color:#38bdf8;">📧 Xray Reality 更换绑定邮箱验证</h2><p>您好 <b>%s</b>！您正在申请将账号绑定邮箱更换为本邮箱地址。</p><p>您的安全验证码为：<b style="font-size:24px;color:#10b981;letter-spacing:2px;">%s</b></p><p style="color:#94a3b8;font-size:12px;">验证码 10 分钟内有效。如非本人操作，请立即检查账号安全。</p></div>`,
		html.EscapeString(realUser), code)
	if ok, msg := notify.SendSMTPEmail(newEmail, "【Xray】更换绑定邮箱验证码", body); !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"code": 500, "msg": "验证码投递失败: " + msg})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": "验证码已成功投递至新邮箱，请前往查收"})
}

func (s *Server) handleUserChangeEmail(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	username := strField(data, "username")
	newEmail := strings.ToLower(strField(data, "new_email"))
	code := strField(data, "code")
	password := strField(data, "password")
	if username == "" || newEmail == "" || code == "" || password == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "所有项均为必填项"})
		return
	}
	if !emailRe.MatchString(newEmail) || len(newEmail) > 120 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "请输入合法有效的新电子邮箱"})
		return
	}
	d := db.Get().DB()
	if d == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"code": 503, "msg": "数据库服务暂不可用，请稍后重试"})
		return
	}
	row := d.QueryRow("SELECT "+db.UserSelectCols+" FROM users WHERE username = ? OR email = ? LIMIT 1", username, username)
	u, err := db.ScanUser(row)
	pwdOK, needsUpgrade := false, false
	if err == nil {
		pwdOK, needsUpgrade = db.VerifyPwd(password, u.PasswordHash)
	}
	if err != nil || u.Status == 0 || !pwdOK {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"code": 401, "msg": "当前账号登录密码验证失败"})
		return
	}
	if needsUpgrade {
		upgraded := db.HashPwd(password)
		if _, uerr := d.Exec("UPDATE users SET password_hash = ? WHERE id = ?", upgraded, u.ID); uerr == nil {
			u.PasswordHash = upgraded
			common.InvalidateAdminAuthCache()
		}
	}

	realUser := u.Username
	var vc struct {
		Code string `json:"code"`
	}
	matched := cache.Get().GetJSON("vcode:change_email:"+realUser+":"+newEmail, &vc) && ctEqual(vc.Code, code)
	if !matched {
		vc.Code = ""
		matched = cache.Get().GetJSON("vcode:change_email:"+username+":"+newEmail, &vc) && ctEqual(vc.Code, code)
	}
	if !matched {
		if ok, _, _ := security.ConsumeRateLimit("otp_fail_chg_email", realUser+":"+newEmail, 5, 600, true); !ok {
			cache.Get().Delete("vcode:change_email:"+realUser+":"+newEmail, "vcode:change_email:"+username+":"+newEmail)
			writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "验证码错误次数过多，已失效，请重新获取"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "新邮箱验证码错误或已失效"})
		return
	}

	var taken int
	_ = d.QueryRow("SELECT COUNT(*) FROM users WHERE email = ? AND username != ?", newEmail, realUser).Scan(&taken)
	if taken > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "该新邮箱已被其他账号占用"})
		return
	}
	if _, err := d.Exec("UPDATE users SET email = ? WHERE id = ?", newEmail, u.ID); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"code": 500, "msg": "邮箱更新失败"})
		return
	}
	u.Email = newEmail
	cache.Get().Delete("vcode:change_email:"+realUser+":"+newEmail, "vcode:change_email:"+username+":"+newEmail)
	security.ResetRateCounter("otp_fail_chg_email", realUser+":"+newEmail, true)
	db.Get().InvalidateUsersCache()
	db.Get().AddUserAuditLog(realUser, "security", "EMAIL_CHANGED", "warn", security.GetClientIP(r), sanitizeUA(r), "", "", 0, "", fmt.Sprintf("账号绑定邮箱已更换为 %s", newEmail))

	notice := fmt.Sprintf("您好 %s，您的账号绑定邮箱已成功更换为 %s。", realUser, newEmail)
	go func(target models.User, body, text string) {
		defer func() { _ = recover() }()
		notify.NotifyUser(target, "【安全通知】账号绑定邮箱已成功修改", body, text)
	}(u, "<p>"+html.EscapeString(notice)+"</p>", notice)
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": "绑定邮箱修改成功！", "new_email": newEmail})
}

func (s *Server) handleUserChangePassword(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	username := strField(data, "username")
	oldPwd := strField(data, "old_password")
	newPwd := strField(data, "new_password")
	if username == "" || oldPwd == "" || newPwd == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "请输入完整密码信息"})
		return
	}
	if len(newPwd) < 6 || len(newPwd) > 128 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "新密码长度需在 6~128 位之间"})
		return
	}
	acctKey := strings.ToLower(username)
	if ok, wait := security.CheckCooldown("chg_pwd_lock", acctKey); !ok {
		writeRateLimit(w, fmt.Sprintf("原密码连续错误次数过多，请 %d 秒后再试", wait), wait, 0, 0)
		return
	}
	d := db.Get().DB()
	if d == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"code": 503, "msg": "数据库服务暂不可用，请稍后重试"})
		return
	}
	var uid int64
	var storedHash string
	var status int
	err := d.QueryRow("SELECT id, password_hash, status FROM users WHERE username = ? LIMIT 1", username).Scan(&uid, &storedHash, &status)
	pwdOK, _ := db.VerifyPwd(oldPwd, storedHash)
	if err != nil || status == 0 || !pwdOK {
		if ok, _, _ := security.ConsumeRateLimit("chg_pwd_fail", acctKey, 5, 600, false); !ok {
			security.SetCooldown("chg_pwd_lock", acctKey, 600)
			writeRateLimit(w, "原密码连续验证错误过多，改密功能已临时锁定 10 分钟", 600, 0, 0)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "原旧密码验证错误"})
		return
	}
	if _, err := d.Exec("UPDATE users SET password_hash = ? WHERE id = ?", db.HashPwd(newPwd), uid); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"code": 500, "msg": "密码更新失败，请稍后重试"})
		return
	}
	common.InvalidateAdminAuthCache()
	security.ResetRateCounter("chg_pwd_fail", acctKey, false)
	db.Get().AddUserAuditLog(username, "security", "PASSWORD_CHANGED", "warn", security.GetClientIP(r), sanitizeUA(r), "", "", 0, "", "自助修改账户登录密码")
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": "密码修改成功，请重新登录"})
}

func (s *Server) handleUserNotifySettings(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	username := strField(data, "username")
	u, status, errMsg := verifyUserAuth(r, data, username)
	if status != http.StatusOK {
		writeJSON(w, status, map[string]any{"code": status, "msg": errMsg})
		return
	}
	notifyType := strField(data, "notify_type")
	if notifyType != "email" && notifyType != "serverchan" {
		notifyType = "email"
	}
	scKey := strField(data, "serverchan_key")
	if len(scKey) > 256 {
		scKey = scKey[:256]
	}
	if _, err := db.Get().DB().Exec("UPDATE users SET notify_type = ?, serverchan_key = ? WHERE id = ?", notifyType, scKey, u.ID); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"code": 500, "msg": "保存通知设置失败"})
		return
	}
	db.Get().AddUserAuditLog(u.Username, "security", "NOTIFY_UPDATED", "info", security.GetClientIP(r), sanitizeUA(r), "", "", 0, "", fmt.Sprintf("更新到期与流量预警通知通道为 %s", notifyType))
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": "通知偏好设置已更新"})
}

func (s *Server) handleUserTestNotify(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	username := strField(data, "username")
	u, status, errMsg := verifyUserAuth(r, data, username)
	if status != http.StatusOK {
		writeJSON(w, status, map[string]any{"code": status, "msg": errMsg})
		return
	}
	if ok, wait := security.CheckCooldown("user_test_notify", u.Username); !ok {
		writeRateLimit(w, fmt.Sprintf("测试通知发送过于频繁，请 %d 秒后再试", wait), wait, 0, 0)
		return
	}
	security.SetCooldown("user_test_notify", u.Username, 30)
	title := "【通知测试】Xray 节点服务消息连通性验证"
	content := fmt.Sprintf("恭喜！您的通知通道验证成功。当前通知通道：%s。", u.NotifyType)
	ok, msg := notify.NotifyUser(u, title, "<h3>"+html.EscapeString(title)+"</h3><p>"+html.EscapeString(content)+"</p>", content)
	if ok {
		writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": "测试消息发送成功"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 500, "msg": msg})
}

func (s *Server) handleDownloadClient(w http.ResponseWriter, r *http.Request) {
	account := strings.TrimSpace(r.URL.Query().Get("username"))
	u, status, errMsg := verifyUserAuth(r, nil, account)
	if status != http.StatusOK {
		writeJSON(w, status, map[string]any{"code": status, "msg": errMsg})
		return
	}
	// Check if a pre-packaged Windows client zip exists in /data/clients
	safeBase := filepath.Base(u.Username)
	if safeBase == u.Username && safeFileUserRe.MatchString(safeBase) && !strings.Contains(safeBase, "..") {
		baseDir, errBase := filepath.Abs(filepath.Join(config.Get().DataDir, "clients"))
		fileName := fmt.Sprintf("v2rayN_WithCore_%s.zip", safeBase)
		candidate, errCand := filepath.Abs(filepath.Join(baseDir, fileName))
		if errBase == nil && errCand == nil && strings.HasPrefix(candidate, baseDir+string(os.PathSeparator)) {
			if fi, err := os.Stat(candidate); err == nil && !fi.IsDir() {
				w.Header().Set("Content-Type", "application/zip")
				w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fileName))
				http.ServeFile(w, r, candidate)
				return
			}
		}
	}
	writeJSON(w, http.StatusNotImplemented, map[string]any{
		"code": 501,
		"msg":  "Go 单二进制版暂不内置 Windows 客户端实时打包下载，请直接复制订阅链接导入 v2rayN 或预置打包文件至 /data/clients",
	})
}

func (s *Server) handleDownloadAPK(w http.ResponseWriter, r *http.Request) {
	for _, candidate := range []string{
		filepath.Join(config.Get().DataDir, "clients", "v2rayNG_latest.apk"),
		filepath.Join(config.Get().DataDir, "v2rayNG_latest.apk"),
	} {
		if fi, err := os.Stat(candidate); err == nil && !fi.IsDir() {
			w.Header().Set("Content-Type", "application/vnd.android.package-archive")
			w.Header().Set("Content-Disposition", `attachment; filename="v2rayNG_latest.apk"`)
			http.ServeFile(w, r, candidate)
			return
		}
	}
	writeJSON(w, http.StatusNotImplemented, map[string]any{
		"code": 501,
		"msg":  "未找到预置 APK 文件，请将 v2rayNG_latest.apk 放置于 /data/clients/ 或通过官方渠道下载",
	})
}

func (s *Server) handleRecharge(w http.ResponseWriter, r *http.Request) {
	ip := security.GetClientIP(r)
	data := decodeJSON(r)
	username := strField(data, "username")
	authUser, status, errMsg := verifyUserAuth(r, data, username)
	if status != http.StatusOK {
		writeJSON(w, status, map[string]any{"code": status, "msg": errMsg})
		return
	}
	username = authUser.Username
	rawCard := strField(data, "card_code")
	if rawCard == "" {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "请输入卡密兑换码"})
		return
	}
	if ok, wait := security.CheckCooldown("card_brute_lock", ip+":"+username); !ok {
		writeRateLimit(w, fmt.Sprintf("检测到连续输入无效卡密，已触发防穷举保护，请 %d 秒后再试", wait), wait, 0, 0)
		return
	}

	seen := map[string]bool{}
	var codes []string
	for _, tok := range cardSplitRe.Split(rawCard, -1) {
		c := strings.ToUpper(strings.TrimSpace(tok))
		if c != "" && !seen[c] {
			seen[c] = true
			codes = append(codes, c)
		}
	}
	if len(codes) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "未识别到有效的卡密格式"})
		return
	}
	if len(codes) > 20 {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "单次最多支持批量核销 20 张卡密"})
		return
	}

	nowStr := time.Now().Format("2006-01-02 15:04:05")
	d := db.Get().DB()
	tx, err := d.Begin()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"code": 500, "msg": "系统忙，请稍后重试"})
		return
	}
	defer func() { _ = tx.Rollback() }()

	u, err := db.ScanUser(tx.QueryRow("SELECT "+db.UserSelectCols+" FROM users WHERE username = ? LIMIT 1", username))
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"code": 404, "msg": "用户不存在"})
		return
	}

	ph := make([]string, len(codes))
	args := make([]any, len(codes))
	for i, c := range codes {
		ph[i] = "?"
		args[i] = c
	}
	rows, err := tx.Query("SELECT code, traffic_gb, days, is_used, COALESCE(is_monthly,0) FROM cards WHERE code IN ("+strings.Join(ph, ",")+")", args...)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"code": 500, "msg": "查询卡密失败"})
		return
	}
	found := map[string]models.Card{}
	for rows.Next() {
		var c models.Card
		if rows.Scan(&c.Code, &c.TrafficGB, &c.Days, &c.IsUsed, &c.IsMonthly) == nil {
			found[c.Code] = c
		}
	}
	_ = rows.Close()

	var candidates []models.Card
	var usedCodes, invalidCodes []string
	for _, code := range codes {
		c, ok := found[code]
		if !ok {
			invalidCodes = append(invalidCodes, code)
		} else if c.IsUsed == 1 {
			usedCodes = append(usedCodes, code)
		} else {
			candidates = append(candidates, c)
		}
	}

	// Atomic CAS redemption to prevent concurrent double-spend
	var validCards []models.Card
	for _, vc := range candidates {
		res, err := tx.Exec("UPDATE cards SET is_used = 1, used_by = ?, used_at = ? WHERE code = ? AND is_used = 0", username, nowStr, vc.Code)
		if err == nil {
			if aff, _ := res.RowsAffected(); aff == 1 {
				validCards = append(validCards, vc)
				continue
			}
		}
		usedCodes = append(usedCodes, vc.Code)
	}

	if len(validCards) == 0 {
		_ = tx.Rollback()
		if ok, _, _ := security.ConsumeRateLimit("card_fail", ip+":"+username, 8, 900, true); !ok {
			security.SetCooldown("card_brute_lock", ip+":"+username, 900)
			writeRateLimit(w, "连续输入无效或已使用的卡密过多，已临时锁定 15 分钟", 900, 0, 0)
			return
		}
		msg := "所提交的卡密全部无效"
		if len(usedCodes) > 0 {
			msg = fmt.Sprintf("卡密已被使用 (共 %d 张)", len(usedCodes))
		}
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": msg})
		return
	}

	totalGB, totalDays := 0, 0
	unlimitedTraffic, lifetimeExp, hasMonthly := false, false, false
	for _, c := range validCards {
		if c.TrafficGB == 0 {
			unlimitedTraffic = true
		} else {
			totalGB += c.TrafficGB
		}
		if c.Days >= 3650 {
			lifetimeExp = true
		} else {
			totalDays += c.Days
		}
		if c.IsMonthly == 1 {
			hasMonthly = true
		}
	}

	newLimit := u.TrafficLimitMB + int64(totalGB)*1024
	if unlimitedTraffic || u.TrafficLimitMB == 0 {
		newLimit = 0
	}
	newExp := "2099-12-31 23:59:59"
	if !lifetimeExp && !strings.HasPrefix(u.ExpireDate, "2099") {
		base := time.Now()
		if parsed, err := time.ParseInLocation("2006-01-02 15:04:05", u.ExpireDate, time.Local); err == nil && parsed.After(base) {
			base = parsed
		}
		newExp = common.NormalizeExpireDate(base.AddDate(0, 0, totalDays).Format("2006-01-02"))
	}
	newIsMonthly := u.IsMonthly
	newResetDay := u.ResetDay
	if newResetDay <= 0 {
		newResetDay = 1
	}
	if hasMonthly {
		newIsMonthly = 1
		newResetDay = time.Now().Day()
	}

	if _, err := tx.Exec("UPDATE users SET traffic_limit_mb = ?, expire_date = ?, is_monthly = ?, reset_day = ? WHERE id = ?",
		newLimit, newExp, newIsMonthly, newResetDay, u.ID); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"code": 500, "msg": "更新配额失败"})
		return
	}
	if err := tx.Commit(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"code": 500, "msg": "提交核销失败"})
		return
	}

	db.Get().InvalidateUsersCache()
	security.ResetRateCounter("card_fail", ip+":"+username, true)
	ua := sanitizeUA(r)
	for _, c := range validCards {
		quotaDesc := fmt.Sprintf("+%d GB", c.TrafficGB)
		if c.TrafficGB == 0 {
			quotaDesc = "不限流量"
		}
		daysDesc := fmt.Sprintf("+%d 天", c.Days)
		if c.Days >= 3650 {
			daysDesc = "永久有效"
		}
		db.Get().AddUserAuditLog(username, "recharge", "CARD_REDEEMED", "success", ip, ua, "", "", float64(c.TrafficGB)*1024, c.Code,
			fmt.Sprintf("在线核销卡密 %s（%s / %s），有效期顺延至 %s", c.Code, quotaDesc, daysDesc, newExp))
	}

	msg := fmt.Sprintf("成功核销 %d 张卡密！", len(validCards))
	if unlimitedTraffic || newLimit == 0 {
		msg += " 流量已设为不限制；"
	} else {
		msg += fmt.Sprintf(" 累计增加 %dGB 流量；", totalGB)
	}
	if lifetimeExp || strings.HasPrefix(newExp, "2099") {
		msg += " 有效期已设为永久有效。"
	} else {
		msg += fmt.Sprintf(" 有效期顺延至 %s。", newExp)
	}
	skipped := len(usedCodes) + len(invalidCodes)
	if skipped > 0 {
		msg += fmt.Sprintf(" (跳过了 %d 张已被使用或无效的卡密)", skipped)
	}

	go func(target models.User, body, text string) {
		defer func() { _ = recover() }()
		notify.NotifyUser(target, "【充值成功】您的套餐配额已更新", body, text)
	}(u, "<p>"+html.EscapeString(msg)+"</p>", msg)
	writeJSON(w, http.StatusOK, map[string]any{
		"code":          200,
		"msg":           msg,
		"valid_count":   len(validCards),
		"skipped_count": skipped,
	})
}
