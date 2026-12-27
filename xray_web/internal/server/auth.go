package server

import (
	"crypto/rand"
	"fmt"
	"html"
	"math/big"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"wimotek/hub-go/internal/cache"
	"wimotek/hub-go/internal/common"
	"wimotek/hub-go/internal/config"
	"wimotek/hub-go/internal/db"
	"wimotek/hub-go/internal/notify"
	"wimotek/hub-go/internal/security"
)

var (
	emailRe    = regexp.MustCompile(`^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}$`)
	usernameRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{2,64}$`)
)

func gen6DigitCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(900000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", 100000+n.Int64()), nil
}

func (s *Server) handleCaptcha(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "data": security.GenerateCaptcha()})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	account := strField(data, "username")
	pwd := strField(data, "password")
	captchaID := strField(data, "captcha_id")
	captchaAns := strField(data, "captcha_ans")
	honeypot := strField(data, "bot_honey_token")

	if account == "" || pwd == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "请输入账号与登录密码"})
		return
	}
	acctKey := strings.ToLower(account)
	if ok, wait := security.CheckCooldown("login_acct_lock", acctKey); !ok {
		writeRateLimit(w, fmt.Sprintf("该账号连续密码错误次数过多，已触发安全保护锁定，请 %d 秒后再试", wait), wait, 0, 0)
		return
	}
	ip := security.GetClientIP(r)
	if ok, msg := security.VerifyCaptcha(captchaID, captchaAns, ip, honeypot); !ok {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": msg})
		return
	}

	d := db.Get().DB()
	if d == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"code": 503, "msg": "数据库服务暂不可用，请稍后重试"})
		return
	}
	row := d.QueryRow("SELECT "+db.UserSelectCols+" FROM users WHERE (username = ? OR email = ?) LIMIT 1", account, account)
	u, err := db.ScanUser(row)
	pwdOK, needsUpgrade := false, false
	if err == nil {
		pwdOK, needsUpgrade = db.VerifyPwd(pwd, u.PasswordHash)
	}
	if err != nil || !pwdOK {
		if err == nil && u.Username != "" {
			db.Get().AddUserAuditLog(u.Username, "login", "LOGIN_FAILED", "warn", ip, sanitizeUA(r), "", "", 0, "", "账号登录密码验证失败")
		}
		if allowed, _, _ := security.ConsumeRateLimit("login_acct_fail", acctKey, 8, 900, false); !allowed {
			security.SetCooldown("login_acct_lock", acctKey, 900)
			writeRateLimit(w, "连续登录密码错误次数过多，该账号已临时安全锁定 15 分钟", 900, 0, 0)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"code": 401, "msg": "账号或密码错误"})
		return
	}
	if u.Status == 0 {
		db.Get().AddUserAuditLog(u.Username, "login", "LOGIN_BLOCKED", "security", ip, sanitizeUA(r), "", "", 0, "", "封禁状态账号尝试登录已被拦截")
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "该账号已被管理员封禁停用"})
		return
	}
	if needsUpgrade {
		upgraded := db.HashPwd(pwd)
		if _, uerr := d.Exec("UPDATE users SET password_hash = ? WHERE id = ?", upgraded, u.ID); uerr == nil {
			u.PasswordHash = upgraded
			common.InvalidateAdminAuthCache()
		}
	}
	if u.IsVerified == 0 {
		db.Get().AddUserAuditLog(u.Username, "login", "LOGIN_BLOCKED", "warn", ip, sanitizeUA(r), "", "", 0, "", "未完成邮箱验证的账号尝试登录已被拦截")
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "账号尚未通过邮箱激活验证"})
		return
	}
	if config.Get().AppMode == "user" && u.Role == "admin" {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "当前节点为纯用户端模式，已屏蔽管理员登录"})
		return
	}
	security.ResetRateCounter("login_acct_fail", acctKey, false)
	db.Get().AddUserAuditLog(u.Username, "login", "LOGIN_SUCCESS", "success", ip, sanitizeUA(r), "", "", 0, "", "Web 控制台账号密码登录成功")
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
			"username": u.Username, "email": u.Email, "role": u.Role, "uuid": u.UUID,
			"status": u.Status, "is_over_quota": isOverQuota, "is_expired": isExpired,
			"effective_status": effectiveStatus,
			"used_mb": float64(int(u.UsedMB*100+0.5)) / 100.0, "limit_mb": u.TrafficLimitMB,
			"expire_date": u.ExpireDate, "is_monthly": u.IsMonthly, "reset_day": resetDay,
			"user_group": u.UserGroup, "sub_url": subURL, "nodes": nodesData,
			"notify_type": notifyType, "serverchan_key": u.ServerChanKey,
			"referral_code": refCode, "invited_by": u.InvitedBy,
			"referral_count": u.ReferralCount, "referral_bonus_gb": u.ReferralBonusGB,
			"referral_bonus_days": u.ReferralBonusDays,
		},
	})
}

func (s *Server) handleSendRegisterCode(w http.ResponseWriter, r *http.Request) {
	if config.Get().AppMode == "admin" {
		writeJSON(w, http.StatusForbidden, map[string]any{"code": 403, "msg": "当前节点为纯管理模式，不开放公网注册"})
		return
	}
	ip := security.GetClientIP(r)
	if banned, wait, reason := security.CheckIPBan(ip); banned {
		writeRateLimit(w, fmt.Sprintf("安全拦截（%s），该 IP 已被临时限制访问，请 %d 秒后再试", reason, wait), wait, 0, 0)
		return
	}
	if ok, _, rem := security.ConsumeRateLimit("send_reg_ip", ip, 5, 300, true); !ok {
		writeRateLimit(w, "发送验证码过于频繁，请 5 分钟后再试", 300, 5, rem)
		return
	}
	data := decodeJSON(r)
	email := strings.ToLower(strField(data, "email"))
	if ok, msg := security.VerifyCaptcha(strField(data, "captcha_id"), strField(data, "captcha_ans"), ip, strField(data, "bot_honey_token")); !ok {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": msg})
		return
	}
	if email == "" || len(email) > 120 || !emailRe.MatchString(email) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "请输入合法的电子邮箱"})
		return
	}
	if ok, wait := security.CheckCooldown("reg_email", email); !ok {
		writeRateLimit(w, fmt.Sprintf("该邮箱请求过于频繁，请 %d 秒后再试", wait), wait, 0, 0)
		return
	}
	if ok, _, _ := security.ConsumeRateLimit("send_mail_daily", ip, 15, 86400, false); !ok {
		writeRateLimit(w, "今日邮件验证码发送次数已达上限，请明天再试", 3600, 0, 0)
		return
	}
	if ok, _, _ := security.ConsumeRateLimit("send_target_daily", email, 10, 86400, false); !ok {
		writeRateLimit(w, "该邮箱今日接收验证码次数已达上限，请明天再试", 3600, 0, 0)
		return
	}
	d := db.Get().DB()
	if d == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"code": 503, "msg": "数据库服务暂不可用，请稍后重试"})
		return
	}
	var cnt int
	_ = d.QueryRow("SELECT COUNT(*) FROM users WHERE email = ?", email).Scan(&cnt)
	if cnt > 0 {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "该邮箱已被注册"})
		return
	}
	code, err := gen6DigitCode()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"code": 500, "msg": "生成安全验证码失败，请稍后重试"})
		return
	}
	security.SetCooldown("reg_email", email, 60)
	_ = cache.Get().SetJSON("vcode:register:"+email, map[string]string{"code": code}, 600)
	security.ResetRateCounter("otp_fail_reg", email, true)

	body := fmt.Sprintf(`<div style="font-family:sans-serif;background:#0f172a;color:#f8fafc;padding:25px;border-radius:8px;"><h2 style="color:#38bdf8;">⚡ Xray Reality 账号激活验证</h2><p>您好！您的激活验证码为：<b style="font-size:24px;color:#10b981;letter-spacing:2px;">%s</b></p><p style="color:#94a3b8;font-size:12px;">验证码 10 分钟内有效。</p></div>`, code)
	if ok, msg := notify.SendSMTPEmail(email, "【Xray】注册账号激活验证码", body); !ok {
		writeJSON(w, http.StatusOK, map[string]any{"code": 500, "msg": msg})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": "激活验证码已发送至您的邮箱，请查收"})
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if config.Get().AppMode == "admin" {
		writeJSON(w, http.StatusForbidden, map[string]any{"code": 403, "msg": "当前节点为纯管理模式，不开放公网注册"})
		return
	}
	data := decodeJSON(r)
	ip := security.GetClientIP(r)
	if strings.TrimSpace(strField(data, "bot_honey_token")) != "" {
		security.BanIP(ip, 1800, "注册触发蜜罐诱饵")
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "安全防护：检测到非人类交互，操作已被拦截封禁"})
		return
	}
	u := strField(data, "username")
	p := strField(data, "password")
	email := strings.ToLower(strField(data, "email"))
	code := strField(data, "code")
	refCode := strings.ToUpper(strField(data, "ref_code"))

	if u == "" || p == "" || email == "" || code == "" {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "所有项均为必填项"})
		return
	}
	if !usernameRe.MatchString(u) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "用户名需为 2~64 位字母、数字或 _.- 组合"})
		return
	}
	if len(email) > 120 || !emailRe.MatchString(email) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "请输入合法的电子邮箱"})
		return
	}
	if len(p) < 6 || len(p) > 128 {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "登录密码长度需在 6~128 位之间"})
		return
	}

	var vc struct {
		Code string `json:"code"`
	}
	if !cache.Get().GetJSON("vcode:register:"+email, &vc) || !ctEqual(vc.Code, code) {
		if ok, _, _ := security.ConsumeRateLimit("otp_fail_reg", email, 5, 600, true); !ok {
			cache.Get().Delete("vcode:register:" + email)
			writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "验证码错误次数过多，已自动失效，请重新获取"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "验证码错误或已失效"})
		return
	}

	store := db.Get()
	regMB, _ := strconv.ParseInt(store.GetSetting("reg_traffic_mb", "1024"), 10, 64)
	if regMB <= 0 {
		regMB = 1024
	}
	regDays, _ := strconv.Atoi(store.GetSetting("reg_expire_days", "1"))
	if regDays <= 0 {
		regDays = 1
	}
	refOn := strings.EqualFold(store.GetSetting("referral_enabled", "true"), "true")
	inviterGB, _ := strconv.Atoi(store.GetSetting("referral_inviter_traffic_gb", "10"))
	inviterDays, _ := strconv.Atoi(store.GetSetting("referral_inviter_days", "30"))
	inviteeGB, _ := strconv.Atoi(store.GetSetting("referral_invitee_traffic_gb", "5"))
	inviteeDays, _ := strconv.Atoi(store.GetSetting("referral_invitee_days", "30"))
	maxPerUser, _ := strconv.Atoi(store.GetSetting("referral_max_per_user", "50"))
	if maxPerUser <= 0 {
		maxPerUser = 50
	}

	d := store.DB()
	if d == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"code": 503, "msg": "数据库服务暂不可用，请稍后重试"})
		return
	}
	tx, err := d.Begin()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"code": 500, "msg": err.Error()})
		return
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	_ = tx.QueryRow("SELECT COUNT(*) FROM users WHERE username = ? OR email = ?", u, email).Scan(&exists)
	if exists > 0 {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "用户名或邮箱已被占用"})
		return
	}

	var invitedBy string
	var bonusMB int64
	var bonusDays int
	if refCode != "" && refOn {
		var invID, invCount int64
		var invName, invExp string
		err := tx.QueryRow("SELECT id, username, COALESCE(expire_date,''), COALESCE(referral_count,0) FROM users WHERE referral_code = ? OR UPPER(username) = ? LIMIT 1", refCode, refCode).
			Scan(&invID, &invName, &invExp, &invCount)
		if err == nil && invName != u && int(invCount) < maxPerUser {
			curExp := time.Now()
			if t, err2 := time.ParseInLocation("2006-01-02 15:04:05", invExp, time.Local); err2 == nil && t.After(curExp) {
				curExp = t
			}
			newExp := "2099-12-31 23:59:59"
			if !strings.HasPrefix(invExp, "2099") {
				newExp = curExp.Add(time.Duration(inviterDays) * 24 * time.Hour).Format("2006-01-02 15:04:05")
			}
			res, err2 := tx.Exec(`UPDATE users SET
				traffic_limit_mb = CASE WHEN traffic_limit_mb = 0 THEN 0 ELSE COALESCE(traffic_limit_mb,0) + ? END,
				expire_date = ?,
				referral_count = COALESCE(referral_count,0) + 1,
				referral_bonus_gb = COALESCE(referral_bonus_gb,0) + ?,
				referral_bonus_days = COALESCE(referral_bonus_days,0) + ?
				WHERE id = ? AND COALESCE(referral_count,0) < ?`,
				int64(inviterGB*1024), newExp, float64(inviterGB), inviterDays, invID, maxPerUser)
			if err2 == nil {
				if aff, _ := res.RowsAffected(); aff == 1 {
					invitedBy = invName
					bonusMB = int64(inviteeGB * 1024)
					bonusDays = inviteeDays
				}
			}
		}
	}

	totalMB := regMB + bonusMB
	totalDays := regDays + bonusDays
	exp := "2099-12-31 23:59:59"
	if totalDays < 3650 {
		exp = time.Now().Add(time.Duration(totalDays) * 24 * time.Hour).Format("2006-01-02") + " 23:59:59"
	}
	myRef := strings.ToUpper(db.RandHex(4))
	_, err = tx.Exec(`INSERT INTO users (username, password_hash, uuid, email, traffic_limit_mb, used_mb, expire_date, role, status, is_verified, notify_type, is_monthly, reset_day, user_group, referral_code, invited_by, referral_count, referral_bonus_gb, referral_bonus_days)
		VALUES (?, ?, ?, ?, ?, 0, ?, 'user', 1, 1, 'email', 0, 1, 'default', ?, ?, 0, 0, 0)`,
		u, db.HashPwd(p), db.NewUUID(), email, totalMB, exp, myRef, invitedBy)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"code": 500, "msg": fmt.Sprintf("注册失败: %v", err)})
		return
	}
	if err := tx.Commit(); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"code": 500, "msg": err.Error()})
		return
	}
	cache.Get().Delete("vcode:register:" + email)
	security.ResetRateCounter("otp_fail_reg", email, true)
	store.InvalidateUsersCache()

	bonusMsg := ""
	if invitedBy != "" {
		bonusMsg = fmt.Sprintf("（含推荐礼包 +%dGB 流量与 +%d 天有效期）", inviteeGB, inviteeDays)
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": fmt.Sprintf("账号激活成功！获赠 %.2fGB 套餐%s", float64(totalMB)/1024.0, bonusMsg)})
}

func (s *Server) handleSendResetCode(w http.ResponseWriter, r *http.Request) {
	ip := security.GetClientIP(r)
	if banned, wait, reason := security.CheckIPBan(ip); banned {
		writeRateLimit(w, fmt.Sprintf("安全拦截（%s），该 IP 已被临时限制访问，请 %d 秒后再试", reason, wait), wait, 0, 0)
		return
	}
	if ok, _, rem := security.ConsumeRateLimit("send_reset_ip", ip, 5, 300, true); !ok {
		writeRateLimit(w, "请求过于频繁，请 5 分钟后再试", 300, 5, rem)
		return
	}
	data := decodeJSON(r)
	email := strings.ToLower(strField(data, "email"))
	if ok, msg := security.VerifyCaptcha(strField(data, "captcha_id"), strField(data, "captcha_ans"), ip, strField(data, "bot_honey_token")); !ok {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": msg})
		return
	}
	if email == "" || len(email) > 120 || !emailRe.MatchString(email) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "请输入合法的电子邮箱"})
		return
	}
	if ok, wait := security.CheckCooldown("reset_email", email); !ok {
		writeRateLimit(w, fmt.Sprintf("该邮箱请求过于频繁，请 %d 秒后再试", wait), wait, 0, 0)
		return
	}
	if ok, _, _ := security.ConsumeRateLimit("send_mail_daily", ip, 15, 86400, false); !ok {
		writeRateLimit(w, "今日邮件发送次数已达上限，请明天再试", 3600, 0, 0)
		return
	}
	if ok, _, _ := security.ConsumeRateLimit("send_target_daily", email, 10, 86400, false); !ok {
		writeRateLimit(w, "该邮箱今日接收验证码次数已达上限，请明天再试", 3600, 0, 0)
		return
	}
	d := db.Get().DB()
	if d == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"code": 503, "msg": "数据库服务暂不可用，请稍后重试"})
		return
	}
	var uname string
	if err := d.QueryRow("SELECT username FROM users WHERE email = ? LIMIT 1", email).Scan(&uname); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"code": 404, "msg": "该邮箱尚未绑定任何账号"})
		return
	}
	code, err := gen6DigitCode()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"code": 500, "msg": "生成安全验证码失败，请稍后重试"})
		return
	}
	security.SetCooldown("reset_email", email, 60)
	_ = cache.Get().SetJSON("vcode:reset:"+email, map[string]string{"code": code}, 600)
	security.ResetRateCounter("otp_fail_reset", email, true)

	body := fmt.Sprintf(`<div style="font-family:sans-serif;background:#0f172a;color:#f8fafc;padding:25px;border-radius:8px;"><h2 style="color:#38bdf8;">🔐 Xray Reality 密码重置验证</h2><p>您好 <b>%s</b>！您的重置验证码为：<b style="font-size:24px;color:#f59e0b;letter-spacing:2px;">%s</b></p></div>`, html.EscapeString(uname), code)
	if ok, msg := notify.SendSMTPEmail(email, "【Xray】找回登录密码验证码", body); !ok {
		writeJSON(w, http.StatusOK, map[string]any{"code": 500, "msg": msg})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": "验证码已发送至您的邮箱"})
}

func (s *Server) handleResetPassword(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	ip := security.GetClientIP(r)
	if strings.TrimSpace(strField(data, "bot_honey_token")) != "" {
		security.BanIP(ip, 1800, "重置密码触发蜜罐诱饵")
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "安全防护：检测到非人类交互，操作已被拦截封禁"})
		return
	}
	email := strings.ToLower(strField(data, "email"))
	code := strField(data, "code")
	newPwd := strField(data, "new_password")
	if email == "" || !emailRe.MatchString(email) || code == "" {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "请填写合法邮箱与验证码"})
		return
	}
	if len(newPwd) < 6 || len(newPwd) > 128 {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "新密码长度需在 6~128 位之间"})
		return
	}
	var vc struct {
		Code string `json:"code"`
	}
	if !cache.Get().GetJSON("vcode:reset:"+email, &vc) || !ctEqual(vc.Code, code) {
		if ok, _, _ := security.ConsumeRateLimit("otp_fail_reset", email, 5, 600, true); !ok {
			cache.Get().Delete("vcode:reset:" + email)
			writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "验证码错误次数过多，已自动失效，请重新获取"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "验证码错误或已失效"})
		return
	}
	d := db.Get().DB()
	if d == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"code": 503, "msg": "数据库服务暂不可用，请稍后重试"})
		return
	}
	var resetUser string
	_ = d.QueryRow("SELECT username FROM users WHERE email = ? LIMIT 1", email).Scan(&resetUser)
	_, _ = d.Exec("UPDATE users SET password_hash = ? WHERE email = ?", db.HashPwd(newPwd), email)
	if resetUser != "" {
		db.Get().AddUserAuditLog(resetUser, "security", "PASSWORD_RESET", "warn", ip, sanitizeUA(r), "", "", 0, "", "通过邮箱验证码完成登录密码找回重置")
	}
	common.InvalidateAdminAuthCache()
	cache.Get().Delete("vcode:reset:" + email)
	security.ResetRateCounter("otp_fail_reset", email, true)
	security.ResetRateCounter("login_acct_fail", email, false)
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": "密码已成功重置，请登录"})
}
