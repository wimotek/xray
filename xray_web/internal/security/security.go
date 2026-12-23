package security

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"html"
	"math"
	"math/big"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"wimotek/hub-go/internal/cache"
	"wimotek/hub-go/internal/config"
)

var cfCIDRs = []string{
	"173.245.48.0/20", "103.21.244.0/22", "103.22.200.0/22", "103.31.4.0/22",
	"141.101.64.0/18", "108.162.192.0/18", "190.93.240.0/20", "188.114.96.0/20",
	"197.234.240.0/22", "198.41.128.0/17", "162.158.0.0/15", "104.16.0.0/13",
	"104.24.0.0/14", "172.64.0.0/13", "131.0.72.0/22",
	"2400:cb00::/32", "2606:4700::/32", "2803:f800::/32", "2405:b500::/32",
	"2405:8100::/32", "2a06:98c0::/29", "2c0f:f248::/32",
}

var cfNets []*net.IPNet

func init() {
	for _, c := range cfCIDRs {
		if _, n, err := net.ParseCIDR(c); err == nil {
			cfNets = append(cfNets, n)
		}
	}
}

func IsCloudflareIP(ipStr string) bool {
	ip := net.ParseIP(strings.Trim(strings.TrimSpace(ipStr), "[]"))
	if ip == nil {
		return false
	}
	for _, n := range cfNets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func IsTrustedProxyPeer(peerIP string) bool {
	mode := strings.ToLower(strings.TrimSpace(config.Get().TrustProxy))
	switch mode {
	case "always", "true", "1", "yes", "all":
		return true
	case "never", "false", "0", "no":
		return false
	}
	clean := strings.Trim(strings.TrimSpace(peerIP), "[]")
	ip := net.ParseIP(clean)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || IsCloudflareIP(clean)
}

func GetClientIP(r *http.Request) string {
	if r == nil {
		return "127.0.0.1"
	}
	peer := r.RemoteAddr
	if h, _, err := net.SplitHostPort(peer); err == nil {
		peer = h
	}
	peer = strings.Trim(strings.TrimSpace(peer), "[]")
	if peer == "" {
		peer = "127.0.0.1"
	}
	if !IsTrustedProxyPeer(peer) {
		return peer
	}

	rightmost := ""
	if fwd := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); fwd != "" {
		parts := strings.Split(fwd, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			cand := strings.Trim(strings.TrimSpace(parts[i]), "[]")
			if net.ParseIP(cand) != nil {
				rightmost = cand
				break
			}
		}
	}

	mode := strings.ToLower(strings.TrimSpace(config.Get().TrustProxy))
	if cfIP := strings.Trim(strings.TrimSpace(r.Header.Get("CF-Connecting-IP")), "[]"); net.ParseIP(cfIP) != nil {
		if mode == "always" || mode == "cloudflare" || mode == "cf" || IsCloudflareIP(peer) || IsCloudflareIP(rightmost) {
			return cfIP
		}
	}
	if rightmost != "" {
		return rightmost
	}
	if realIP := strings.Trim(strings.TrimSpace(r.Header.Get("X-Real-IP")), "[]"); net.ParseIP(realIP) != nil {
		return realIP
	}
	return peer
}

func IsWhitelistedIP(ip string) bool {
	clean := strings.Trim(strings.TrimSpace(ip), "[]")
	if clean == "" {
		return false
	}
	return config.Get().RateWhitelist[clean]
}

func BanIP(ip string, durationSeconds int, reason string) {
	if !config.Get().RateLimitOn || ip == "" || IsWhitelistedIP(ip) {
		return
	}
	clean := strings.TrimSpace(ip)
	if len(clean) > 120 {
		clean = clean[:120]
	}
	if durationSeconds < 60 {
		durationSeconds = 60
	}
	_ = cache.Get().SetJSON("ip_ban:"+clean, map[string]any{
		"until":  float64(time.Now().Unix()) + float64(durationSeconds),
		"reason": reason,
	}, durationSeconds)
}

func CheckIPBan(ip string) (bool, int, string) {
	if !config.Get().RateLimitOn || ip == "" || IsWhitelistedIP(ip) {
		return false, 0, ""
	}
	clean := strings.TrimSpace(ip)
	if len(clean) > 120 {
		clean = clean[:120]
	}
	var m struct {
		Until  float64 `json:"until"`
		Reason string  `json:"reason"`
	}
	if cache.Get().GetJSON("ip_ban:"+clean, &m) {
		now := float64(time.Now().Unix())
		if m.Until > now {
			wait := int(math.Ceil(m.Until - now))
			if wait < 1 {
				wait = 1
			}
			reason := m.Reason
			if reason == "" {
				reason = "异常请求拦截"
			}
			return true, wait, reason
		}
	}
	return false, 0, ""
}

func ConsumeRateLimit(scope, identifier string, limit, windowSeconds int, sliding bool) (bool, int, int) {
	if !config.Get().RateLimitOn || limit <= 0 || windowSeconds <= 0 {
		return true, 0, limit
	}
	safeID := strings.TrimSpace(identifier)
	if safeID == "" {
		safeID = "unknown"
	}
	if len(safeID) > 120 {
		safeID = safeID[:120]
	}
	if IsWhitelistedIP(safeID) {
		return true, 0, limit
	}
	if !sliding || windowSeconds >= 3600 {
		key := fmt.Sprintf("rl:%s:%s", scope, safeID)
		cur := int(cache.Get().IncrWithTTL(key, windowSeconds))
		rem := limit - cur
		if rem < 0 {
			rem = 0
		}
		return cur <= limit, cur, rem
	}
	now := float64(time.Now().UnixNano()) / 1e9
	currBucket := int64(now / float64(windowSeconds))
	prevBucket := currBucket - 1
	elapsed := now - float64(currBucket*int64(windowSeconds))
	prevWeight := 1.0 - elapsed/float64(windowSeconds)
	if prevWeight < 0 {
		prevWeight = 0
	}
	currKey := fmt.Sprintf("rl:%s:%s:%d", scope, safeID, currBucket)
	prevKey := fmt.Sprintf("rl:%s:%s:%d", scope, safeID, prevBucket)

	currCount := cache.Get().IncrWithTTL(currKey, windowSeconds*2)
	prevCount := int64(0)
	if raw, ok := cache.Get().Get(prevKey); ok {
		prevCount, _ = strconv.ParseInt(raw, 10, 64)
	}
	est := float64(prevCount)*prevWeight + float64(currCount)
	rem := int(math.Floor(float64(limit) - est))
	if rem < 0 {
		rem = 0
	}
	return est <= float64(limit), int(math.Ceil(est)), rem
}

func CheckCooldown(scope, identifier string) (bool, int) {
	if !config.Get().RateLimitOn {
		return true, 0
	}
	safeID := strings.TrimSpace(identifier)
	if safeID == "" {
		safeID = "unknown"
	}
	var m struct {
		Until float64 `json:"until"`
	}
	if cache.Get().GetJSON(fmt.Sprintf("cd:%s:%s", scope, safeID), &m) {
		now := float64(time.Now().Unix())
		if m.Until > now {
			wait := int(math.Ceil(m.Until - now))
			if wait < 1 {
				wait = 1
			}
			return false, wait
		}
	}
	return true, 0
}

func SetCooldown(scope, identifier string, seconds int) {
	if !config.Get().RateLimitOn || seconds <= 0 {
		return
	}
	safeID := strings.TrimSpace(identifier)
	if safeID == "" {
		safeID = "unknown"
	}
	_ = cache.Get().SetJSON(fmt.Sprintf("cd:%s:%s", scope, safeID), map[string]any{
		"until": float64(time.Now().Unix()) + float64(seconds),
	}, seconds)
}

func ResetRateCounter(scope, identifier string, sliding bool) {
	safeID := strings.TrimSpace(identifier)
	if safeID == "" {
		safeID = "unknown"
	}
	if !sliding {
		cache.Get().Delete(fmt.Sprintf("rl:%s:%s", scope, safeID))
	} else {
		cache.Get().DeletePrefix(fmt.Sprintf("rl:%s:%s", scope, safeID))
	}
}

// --- Adaptive Anti-Bot Captcha ---

var cnNums = map[int]string{
	0: "零", 1: "一", 2: "二", 3: "三", 4: "四", 5: "五", 6: "六", 7: "七", 8: "八", 9: "九", 10: "十",
	11: "十一", 12: "十二", 13: "十三", 14: "十四", 15: "十五", 16: "十六", 17: "十七", 18: "十八", 19: "十九", 20: "二十",
}

var captchaPalette = []string{"#38bdf8", "#818cf8", "#34d399", "#f472b6", "#fbbf24", "#f87171", "#a78bfa", "#2dd4bf", "#60a5fa"}
var noisePalette = []string{
	"rgba(56,189,248,0.42)", "rgba(129,140,248,0.42)", "rgba(52,211,153,0.36)",
	"rgba(244,114,182,0.36)", "rgba(251,191,36,0.36)", "rgba(148,163,184,0.30)",
}

func randInt(minV, maxV int) int {
	if maxV <= minV {
		return minV
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(maxV-minV+1)))
	if err != nil {
		return minV
	}
	return minV + int(n.Int64())
}

func randFloat(minV, maxV float64) float64 {
	return minV + (float64(randInt(0, 10000))/10000.0)*(maxV-minV)
}

func cn(n int) string {
	if s, ok := cnNums[n]; ok {
		return s
	}
	return strconv.Itoa(n)
}

func genChallenge() (expr, ans, hint string) {
	roll := randInt(1, 100)
	switch {
	case roll <= 45:
		op := randInt(0, 2)
		if op == 0 {
			a, b := randInt(1, 15), randInt(1, 15)
			return fmt.Sprintf("%s加%d=?", cn(a), b), strconv.Itoa(a + b), "计算结果"
		} else if op == 1 {
			a := randInt(10, 25)
			b := randInt(1, a-1)
			return fmt.Sprintf("%d减%s=?", a, cn(b)), strconv.Itoa(a - b), "计算结果"
		}
		a, b := randInt(2, 9), randInt(2, 9)
		return fmt.Sprintf("%s乘%d=?", cn(a), b), strconv.Itoa(a * b), "计算结果"
	case roll <= 70:
		a, b := randInt(3, 20), randInt(3, 20)
		for a == b {
			b = randInt(3, 20)
		}
		if randInt(0, 1) == 0 {
			bigV := a
			if b > bigV {
				bigV = b
			}
			return fmt.Sprintf("%d与%d谁大?", a, b), strconv.Itoa(bigV), "数字答案"
		}
		smallV := a
		if b < smallV {
			smallV = b
		}
		return fmt.Sprintf("%d与%d谁小?", a, b), strconv.Itoa(smallV), "数字答案"
	default:
		charset := "23456789ABCDEFGHJKMNPQRSTUVWXYZ"
		var sb strings.Builder
		for i := 0; i < 4; i++ {
			sb.WriteByte(charset[randInt(0, len(charset)-1)])
		}
		code := sb.String()
		return code, code, "4位字符(忽略大小写)"
	}
}

func buildCharSVG(ch string, tx, ty float64, fontSz int, extra string) string {
	rot := randFloat(-18, 18)
	skew := randFloat(-12, 12)
	col := captchaPalette[randInt(0, len(captchaPalette)-1)]
	dx := randFloat(-30, 30)
	dy := randFloat(-14, 14)
	rx, ry := tx-dx, ty-dy
	return fmt.Sprintf(
		`<g transform="translate(%.1f,%.1f)" %s><text x="%.1f" y="%.1f" text-anchor="middle" dominant-baseline="middle" fill="%s" stroke="#060a12" stroke-width="0.55" paint-order="stroke fill" font-family="system-ui,Arial,sans-serif" font-size="%d" font-weight="700" transform="rotate(%.1f %.1f %.1f) skewX(%.1f)">%s</text></g>`,
		dx, dy, extra, rx, ry, col, fontSz, rot, rx, ry, skew, html.EscapeString(ch),
	)
}

func renderHardenedSVG(expr string) string {
	const w, h = 148, 44
	uidBytes := make([]byte, 4)
	_, _ = rand.Read(uidBytes)
	uid := hex.EncodeToString(uidBytes)

	var sb strings.Builder
	fmt.Fprintf(&sb, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" style="background:#080d1a;border-radius:6px;user-select:none;cursor:pointer;" title="点击图片刷新验证码">`, w, h, w, h)
	fmt.Fprintf(&sb, `<defs><linearGradient id="bg_%s" x1="0%%" y1="0%%" x2="100%%" y2="100%%"><stop offset="0%%" stop-color="#080d1a"/><stop offset="100%%" stop-color="#0f192d"/></linearGradient><clipPath id="cp_%s"><rect x="-12" y="-12" width="1" height="1"/></clipPath><filter id="wp_%s" filterUnits="userSpaceOnUse" x="-12" y="-12" width="%d" height="%d"><feTurbulence type="fractalNoise" baseFrequency="%.3f %.3f" numOctaves="2" seed="%d" result="ns"/><feDisplacementMap in="SourceGraphic" in2="ns" scale="%.2f" xChannelSelector="R" yChannelSelector="G"/></filter></defs>`,
		uid, uid, uid, w+24, h+24, randFloat(0.03, 0.045), randFloat(0.055, 0.08), randInt(1, 9999), randFloat(2.4, 3.4))

	decoys := []rune("0123456789ABCDEFGHJKMNPQRSTUVWXYZ加减乘大小一二三四五六七八九十=?")
	for i := 0; i < 6; i++ {
		sb.WriteString(buildCharSVG(string(decoys[randInt(0, len(decoys)-1)]), randFloat(12, w-12), randFloat(14, h-12), randInt(15, 19), ""))
	}
	fmt.Fprintf(&sb, `<rect width="100%%" height="100%%" fill="url(#bg_%s)" rx="6" stroke="#1e293b" stroke-width="1"/>`, uid)
	for i := 0; i < 24; i++ {
		fmt.Fprintf(&sb, `<circle cx="%d" cy="%d" r="%.1f" fill="%s"/>`, randInt(4, w-4), randInt(4, h-4), randFloat(0.7, 1.9), noisePalette[randInt(0, len(noisePalette)-1)])
	}
	for i := 0; i < 6; i++ {
		x1, y1 := randInt(4, w-14), randInt(4, h-6)
		fmt.Fprintf(&sb, `<line x1="%d" y1="%d" x2="%d" y2="%d" stroke="%s" stroke-width="1.1"/>`, x1, y1, x1+randInt(-14, 14), y1+randInt(-10, 10), noisePalette[randInt(0, len(noisePalette)-1)])
	}

	runes := []rune(expr)
	total := len(runes)
	margin := 8
	if total <= 4 {
		margin = 12
	}
	step := float64(w-margin*2) / float64(max(1, total))
	fMin, fMax := 15, 18
	if total <= 4 {
		fMin, fMax = 18, 21
	}
	nodes := make([]string, 0, total+2)
	for i, ch := range runes {
		bx := float64(margin) + float64(i)*step + step/2 + randFloat(-1.5, 1.5)
		by := float64(h)/2 + 1 + randFloat(-2.8, 2.8)
		nodes = append(nodes, buildCharSVG(string(ch), bx, by, randInt(fMin, fMax), ""))
	}
	for i := 0; i < 2; i++ {
		nodes = append(nodes, buildCharSVG(string(decoys[randInt(0, len(decoys)-1)]), randFloat(15, w-15), randFloat(14, h-12), randInt(15, 19), fmt.Sprintf(`clip-path="url(#cp_%s)"`, uid)))
	}
	for i := len(nodes) - 1; i > 0; i-- {
		j := randInt(0, i)
		nodes[i], nodes[j] = nodes[j], nodes[i]
	}
	fmt.Fprintf(&sb, `<g filter="url(#wp_%s)">%s</g>`, uid, strings.Join(nodes, ""))
	for i := 0; i < 3; i++ {
		fmt.Fprintf(&sb, `<path d="M %d,%d C %d,%d %d,%d %d,%d" fill="none" stroke="%s" stroke-width="%.1f"/>`,
			randInt(0, 16), randInt(6, h-6), randInt(28, 65), randInt(3, h-3), randInt(78, 120), randInt(3, h-3), randInt(w-16, w), randInt(6, h-6),
			noisePalette[randInt(0, len(noisePalette)-1)], randFloat(0.9, 1.5))
	}
	sb.WriteString(`</svg>`)
	return sb.String()
}

func GenerateCaptcha() map[string]any {
	expr, ans, hint := genChallenge()
	cidBytes := make([]byte, 8)
	_, _ = rand.Read(cidBytes)
	cid := hex.EncodeToString(cidBytes)
	now := float64(time.Now().UnixNano()) / 1e9
	_ = cache.Get().SetJSON("captcha:"+cid, map[string]any{
		"answer":     strings.ToUpper(ans),
		"expire_at":  now + 300,
		"created_at": now,
	}, 300)
	return map[string]any{
		"captcha_id": cid,
		"svg":        renderHardenedSVG(expr),
		"hint":       hint,
	}
}

func checkCaptchaIPLock(ip string) (bool, string) {
	if ip == "" || ip == "127.0.0.1" || ip == "localhost" || ip == "::1" || IsWhitelistedIP(ip) {
		return true, ""
	}
	if banned, wait, reason := CheckIPBan(ip); banned {
		return false, fmt.Sprintf("安全熔断（%s），该 IP 已被临时限制访问，请 %d 秒后再试", reason, wait)
	}
	var lock struct {
		LockUntil float64 `json:"lock_until"`
	}
	if cache.Get().GetJSON("ip_lock:"+ip, &lock) {
		now := float64(time.Now().Unix())
		if lock.LockUntil > now {
			mins := int(math.Ceil((lock.LockUntil - now) / 60.0))
			if mins < 1 {
				mins = 1
			}
			return false, fmt.Sprintf("安全熔断：检测到高频失败尝试，该IP已被临时锁定，请 %d 分钟后再试", mins)
		}
	}
	return true, ""
}

func recordCaptchaAttempt(ip string, ok bool) {
	if ip == "" || ip == "127.0.0.1" || ip == "localhost" || ip == "::1" || IsWhitelistedIP(ip) {
		return
	}
	if ok {
		cache.Get().Delete("ip_fail:"+ip, "ip_lock:"+ip)
		return
	}
	fails := cache.Get().IncrWithTTL("ip_fail:"+ip, 900)
	if fails >= 5 {
		strikes := cache.Get().IncrWithTTL("ip_strike:"+ip, 86400)
		dur := 900 * (1 << max(0, int(strikes)-1))
		if dur > 3600 {
			dur = 3600
		}
		_ = cache.Get().SetJSON("ip_lock:"+ip, map[string]any{"lock_until": float64(time.Now().Unix()) + float64(dur)}, dur)
		cache.Get().Delete("ip_fail:" + ip)
		if strikes >= 2 {
			BanIP(ip, dur, "多次触发人机验证熔断")
		}
	}
}

func VerifyCaptcha(cid, ans, clientIP, honeypot string) (bool, string) {
	if strings.TrimSpace(honeypot) != "" {
		if clientIP != "" {
			BanIP(clientIP, 1800, "触发蜜罐诱饵")
			recordCaptchaAttempt(clientIP, false)
		}
		return false, "安全防护：检测到非人类交互，操作已被拦截封禁"
	}
	if clientIP != "" {
		if ok, msg := checkCaptchaIPLock(clientIP); !ok {
			return false, msg
		}
	}
	if strings.TrimSpace(cid) == "" || strings.TrimSpace(ans) == "" {
		return false, "请输入验证码计算结果或答案"
	}
	var row struct {
		Answer    string  `json:"answer"`
		ExpireAt  float64 `json:"expire_at"`
		CreatedAt float64 `json:"created_at"`
	}
	if !cache.Get().PopJSON("captcha:"+cid, &row) {
		return false, "验证码已失效或已被使用，请点击图片刷新"
	}
	now := float64(time.Now().UnixNano()) / 1e9
	if now > row.ExpireAt {
		return false, "验证码已超时过期，请点击图片刷新"
	}
	if row.CreatedAt > 0 && (now-row.CreatedAt) < 0.5 {
		if clientIP != "" {
			recordCaptchaAttempt(clientIP, false)
		}
		return false, "人机交互过快，请人工辨识并重新输入"
	}
	clean := func(s string) string {
		s = strings.ToUpper(strings.TrimSpace(s))
		s = strings.ReplaceAll(s, "=", "")
		s = strings.ReplaceAll(s, " ", "")
		return s
	}
	if clean(ans) != clean(row.Answer) {
		if clientIP != "" {
			recordCaptchaAttempt(clientIP, false)
		}
		return false, "防机器人验证答案错误，请仔细辨识并重试"
	}
	if clientIP != "" {
		recordCaptchaAttempt(clientIP, true)
	}
	return true, "验证通过"
}
