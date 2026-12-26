package common

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"wimotek/hub-go/internal/cache"
	"wimotek/hub-go/internal/config"
	"wimotek/hub-go/internal/db"
	"wimotek/hub-go/internal/models"
	"wimotek/hub-go/internal/security"
)

const (
	HeartbeatOnlineSec  = 135
	DefaultRealityDest  = "www.amd.com:443"
	DefaultRealitySNI   = "www.amd.com"
	RealityPresetsKey   = "reality_sni_presets"
)

type RealityPreset struct {
	SNI         string   `json:"sni"`
	ServerNames []string `json:"server_names"`
	Dest        string   `json:"dest"`
	Label       string   `json:"label"`
	Region      string   `json:"region"`
}

var SafeRealityTargets = []RealityPreset{
	{Dest: "www.amd.com:443", SNI: "www.amd.com", ServerNames: []string{"www.amd.com", "amd.com"}, Label: "AMD 官网", Region: "全球 Akamai"},
	{Dest: "www.nvidia.com:443", SNI: "www.nvidia.com", ServerNames: []string{"www.nvidia.com", "nvidia.com", "developer.nvidia.com"}, Label: "NVIDIA 官网", Region: "全球低噪"},
	{Dest: "www.intel.com:443", SNI: "www.intel.com", ServerNames: []string{"www.intel.com", "intel.com"}, Label: "Intel 官网", Region: "欧美/全球"},
	{Dest: "www.logitech.com:443", SNI: "www.logitech.com", ServerNames: []string{"www.logitech.com", "logitech.com"}, Label: "Logitech 罗技", Region: "欧美/亚太"},
	{Dest: "www.samsung.com:443", SNI: "www.samsung.com", ServerNames: []string{"www.samsung.com", "samsung.com"}, Label: "Samsung 三星", Region: "日韩/亚太优"},
	{Dest: "www.sony.com:443", SNI: "www.sony.com", ServerNames: []string{"www.sony.com", "sony.com"}, Label: "Sony 索尼", Region: "日韩/美西优"},
	{Dest: "www.asus.com:443", SNI: "www.asus.com", ServerNames: []string{"www.asus.com", "asus.com"}, Label: "ASUS 华硕", Region: "亚太/新加坡优"},
	{Dest: "www.dell.com:443", SNI: "www.dell.com", ServerNames: []string{"www.dell.com", "dell.com"}, Label: "Dell 戴尔", Region: "北美/欧洲"},
	{Dest: "www.cisco.com:443", SNI: "www.cisco.com", ServerNames: []string{"www.cisco.com", "cisco.com"}, Label: "Cisco 思科", Region: "企业网络"},
	{Dest: "www.oracle.com:443", SNI: "www.oracle.com", ServerNames: []string{"www.oracle.com", "oracle.com"}, Label: "Oracle 甲骨文", Region: "全球云商"},
	{Dest: "www.siemens.com:443", SNI: "www.siemens.com", ServerNames: []string{"www.siemens.com", "siemens.com"}, Label: "Siemens 西门子", Region: "欧洲节点优"},
	{Dest: "www.mozilla.org:443", SNI: "www.mozilla.org", ServerNames: []string{"www.mozilla.org", "addons.mozilla.org", "developer.mozilla.org"}, Label: "Mozilla 官网", Region: "全球开源"},
}

type CNAppPreset struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Group   string   `json:"group"`
	Domains []string `json:"domains"`
}

var CNAppPresets = []CNAppPreset{
	{ID: "wechat", Label: "微信", Group: "社交", Domains: []string{"weixin.qq.com", "wechat.com", "qlogo.cn", "wx.qq.com", "tenpay.com", "qpic.cn", "servicewechat.com", "wx.gtimg.com", "wx.qlogo.cn", "mmbiz.qpic.cn", "wechatapp.com", "wxs.qq.com"}},
	{ID: "qq", Label: "QQ / 腾讯", Group: "社交", Domains: []string{"qq.com", "gtimg.cn", "gtimg.com", "qcloud.com", "im.qq.com", "qzone.com", "idqqimg.com", "qqmail.com"}},
	{ID: "alipay", Label: "支付宝 / 蚂蚁", Group: "支付", Domains: []string{"alipay.com", "alipayobjects.com", "antgroup.com", "mybank.cn", "alipaydns.com", "alipaylog.com"}},
	{ID: "bank", Label: "国内银行 / 云闪付", Group: "支付", Domains: []string{"unionpay.com", "95516.com", "icbc.com.cn", "ccb.com", "cmbchina.com", "abchina.com", "boc.cn", "bankcomm.com", "psbc.com", "cib.com.cn", "pingan.com"}},
	{ID: "taobao", Label: "淘宝 / 天猫 / 阿里", Group: "电商", Domains: []string{"taobao.com", "tmall.com", "alicdn.com", "1688.com", "cainiao.com", "tbcache.com", "mmstat.com", "goofish.com"}},
	{ID: "jd", Label: "京东", Group: "电商", Domains: []string{"jd.com", "360buyimg.com", "jd.hk", "jdcloud.com", "jcloudcs.com"}},
	{ID: "baidu", Label: "百度", Group: "综合", Domains: []string{"baidu.com", "bdstatic.com", "baidupcs.com", "bdimg.com", "baidustatic.com"}},
	{ID: "bilibili", Label: "B站 / 哔哩哔哩", Group: "影音", Domains: []string{"bilibili.com", "hdslb.com", "bilivideo.com", "bilivideo.cn", "biliapi.net", "biliapi.com", "acgvideo.com"}},
	{ID: "douyin", Label: "抖音 / 字节跳动", Group: "影音", Domains: []string{"douyin.com", "iesdouyin.com", "snssdk.com", "byteimg.com", "douyinvod.com", "toutiao.com", "pstatp.com", "bytedance.com", "douyinpic.com"}},
	{ID: "netease", Label: "网易 / 网易云", Group: "影音", Domains: []string{"163.com", "126.net", "126.com", "music.163.com", "music.126.net", "netease.com", "ydstatic.com"}},
	{ID: "zhihu", Label: "知乎", Group: "社区", Domains: []string{"zhihu.com", "zhimg.com"}},
	{ID: "apple_cn", Label: "Apple 国区 / 云上贵州", Group: "系统", Domains: []string{"icloud.com.cn", "apple.com.cn", "aaplimg.com", "cdn-apple.com"}},
}

var (
	sniDomainRe  = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$`)
	splitRe      = regexp.MustCompile(`[,;\s]+`)
	nonHexRe     = regexp.MustCompile(`[^0-9a-fA-F]`)
	expireDateRe = regexp.MustCompile(`(\d{4})-(\d{1,2})-(\d{1,2})(?:\s+(\d{1,2}):(\d{1,2})(?::(\d{1,2}))?)?`)
	recoverable  = map[string]bool{"offline": true, "heartbeat_lost": true, "xray_unhealthy": true, "tunnel_disconnected": true}
	cnAppIDSet   = func() map[string]bool {
		m := make(map[string]bool, len(CNAppPresets))
		for _, p := range CNAppPresets {
			m[p.ID] = true
		}
		return m
	}()
	adminAuthMu     sync.RWMutex
	adminAuthCache  = map[string]time.Time{}
	adminCacheKey   = func() []byte {
		b := make([]byte, 32)
		_, _ = rand.Read(b)
		return b
	}()
)

func NormalizeCNBlockApps(raw string) string {
	seen := map[string]bool{}
	var out []string
	repl := strings.NewReplacer("，", ",", ";", ",", "\n", ",", "\r", ",", " ", ",")
	for _, part := range strings.Split(repl.Replace(raw), ",") {
		id := strings.ToLower(strings.TrimSpace(part))
		if id != "" && cnAppIDSet[id] && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return strings.Join(out, ",")
}

func NormalizeCNBlockDomains(raw string) string {
	seen := map[string]bool{}
	var out []string
	repl := strings.NewReplacer("，", ",", ";", ",", "\n", ",", "\r", ",", " ", ",")
	for _, part := range strings.Split(repl.Replace(raw), ",") {
		s := strings.ToLower(strings.TrimSpace(part))
		s = strings.TrimPrefix(s, "domain:")
		s = strings.TrimPrefix(s, "full:")
		if i := strings.Index(s, "://"); i >= 0 {
			s = s[i+3:]
		}
		for _, sep := range []string{"/", "?", "#"} {
			if i := strings.Index(s, sep); i >= 0 {
				s = s[:i]
			}
		}
		if i := strings.Index(s, ":"); i >= 0 {
			s = s[:i]
		}
		s = strings.Trim(s, ".")
		if s == "" || !strings.Contains(s, ".") || strings.ContainsAny(s, " \t\r\n*\"'<>\\") {
			continue
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
			if len(out) >= 100 {
				break
			}
		}
	}
	return strings.Join(out, ",")
}

func matchSNIDomain(s string) bool {
	return len(s) >= 3 && len(s) <= 253 && sniDomainRe.MatchString(s)
}

func randIdx(n int) int {
	if n <= 1 {
		return 0
	}
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0
	}
	return int(v.Int64())
}

func NormalizeSNIDomain(raw string) string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return ""
	}
	for _, sep := range []string{",", ";", "\n"} {
		if i := strings.Index(text, sep); i >= 0 {
			text = strings.TrimSpace(text[:i])
		}
	}
	if i := strings.Index(text, "://"); i >= 0 {
		text = text[i+3:]
	}
	for _, sep := range []string{"/", "?", "#"} {
		if i := strings.Index(text, sep); i >= 0 {
			text = text[:i]
		}
	}
	if i := strings.Index(text, ":"); i >= 0 {
		text = text[:i]
	}
	text = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(text), "."))
	if !matchSNIDomain(text) || net.ParseIP(text) != nil {
		return ""
	}
	parts := strings.Split(text, ".")
	if _, err := strconv.Atoi(parts[len(parts)-1]); err == nil {
		return ""
	}
	return text
}

func NormalizeSNIList(raw string, maxItems int) []string {
	if maxItems <= 0 {
		maxItems = 20
	}
	seen := map[string]bool{}
	var out []string
	for _, part := range splitRe.Split(strings.TrimSpace(raw), -1) {
		if part == "" {
			continue
		}
		d := NormalizeSNIDomain(part)
		if d != "" && !seen[d] {
			seen[d] = true
			out = append(out, d)
			if len(out) >= maxItems {
				break
			}
		}
	}
	return out
}

func NormalizeRealityDest(rawDest, fallbackSNI string) string {
	text := strings.TrimSpace(rawDest)
	if text == "" {
		if fallbackSNI != "" {
			return fallbackSNI + ":443"
		}
		return ""
	}
	if i := strings.Index(text, "://"); i >= 0 {
		text = text[i+3:]
	}
	for _, sep := range []string{"/", "?", "#"} {
		if i := strings.Index(text, sep); i >= 0 {
			text = text[:i]
		}
	}
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "[") {
		end := strings.Index(text, "]")
		if end < 0 {
			return ""
		}
		host := strings.TrimSpace(text[1:end])
		if net.ParseIP(host) == nil {
			return ""
		}
		port := 443
		rest := strings.TrimSpace(text[end+1:])
		if strings.HasPrefix(rest, ":") {
			p, err := strconv.Atoi(rest[1:])
			if err != nil || p < 1 || p > 65535 {
				return ""
			}
			port = p
		} else if rest != "" {
			return ""
		}
		return fmt.Sprintf("[%s]:%d", host, port)
	}
	host := text
	port := 443
	if i := strings.LastIndex(text, ":"); i >= 0 {
		p, err := strconv.Atoi(strings.TrimSpace(text[i+1:]))
		if err != nil || p < 1 || p > 65535 {
			return ""
		}
		host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(text[:i])), ".")
		port = p
	} else {
		host = strings.TrimSuffix(strings.ToLower(host), ".")
	}
	if host == "" {
		return ""
	}
	if net.ParseIP(host) != nil || matchSNIDomain(host) || host == "localhost" {
		return fmt.Sprintf("%s:%d", host, port)
	}
	return ""
}

func SplitDestHostPort(dest string) (string, int) {
	if h, pStr, err := net.SplitHostPort(dest); err == nil {
		if p, err2 := strconv.Atoi(pStr); err2 == nil && p > 0 {
			return h, p
		}
	}
	return strings.Trim(dest, "[]"), 443
}

func GetRealityPresets() []RealityPreset {
	raw := strings.TrimSpace(db.Get().GetSetting(RealityPresetsKey, ""))
	if raw != "" {
		var parsed []RealityPreset
		if json.Unmarshal([]byte(raw), &parsed) == nil && len(parsed) > 0 {
			return parsed
		}
	}
	out := make([]RealityPreset, len(SafeRealityTargets))
	copy(out, SafeRealityTargets)
	return out
}

func SaveRealityPresets(presets []RealityPreset) []RealityPreset {
	if len(presets) == 0 {
		presets = append([]RealityPreset{}, SafeRealityTargets...)
	}
	if len(presets) > 200 {
		presets = presets[:200]
	}
	b, _ := json.Marshal(presets)
	db.Get().SetSetting(RealityPresetsKey, string(b))
	return presets
}

func IsPlaceholderRealityTarget(dest string, snis []string) bool {
	isPH := func(h string) bool {
		h = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(h), "."))
		return h == "" || h == "www.microsoft.com" || h == "microsoft.com"
	}
	dh, _ := SplitDestHostPort(dest)
	if len(snis) == 0 {
		return isPH(dh)
	}
	allPH := true
	for _, s := range snis {
		if !isPH(s) {
			allPH = false
			break
		}
	}
	return allPH && isPH(dh)
}

func PickRandomRealityPreset() (dest, primarySNI, serverNamesStr string, snis []string) {
	presets := GetRealityPresets()
	picked := presets[randIdx(len(presets))]
	if len(picked.ServerNames) > 0 {
		snis = append([]string{}, picked.ServerNames...)
	} else if picked.SNI != "" {
		snis = []string{picked.SNI}
	} else {
		snis = []string{DefaultRealitySNI}
	}
	primarySNI = snis[0]
	dest = NormalizeRealityDest(picked.Dest, primarySNI)
	if dest == "" {
		dest = primarySNI + ":443"
	}
	return dest, primarySNI, strings.Join(snis, ","), snis
}

func VerifyRealitySNITarget(rawSNI, rawDest string, timeout time.Duration) map[string]any {
	snis := NormalizeSNIList(rawSNI, 12)
	if len(snis) == 0 {
		return map[string]any{
			"valid": false, "grade": "invalid", "sni": strings.TrimSpace(rawSNI), "server_names": []string{},
			"dest": strings.TrimSpace(rawDest), "passed_count": 0, "total_count": 0,
			"passed_snis": []string{}, "failed_snis": []string{}, "items": []any{}, "warnings": []string{},
			"summary": "SNI 域名格式无效（请输入标准域名，多 SNI 请用逗号分隔）",
		}
	}
	primary := snis[0]
	dest := NormalizeRealityDest(rawDest, primary)
	if dest == "" {
		return map[string]any{
			"valid": false, "grade": "invalid", "sni": primary, "server_names": snis,
			"dest": rawDest, "passed_count": 0, "total_count": len(snis),
			"passed_snis": []string{}, "failed_snis": snis, "items": []any{}, "warnings": []string{},
			"summary": "回落目标 (dest) 格式无效",
		}
	}
	host, port := SplitDestHostPort(dest)
	ips, err := net.LookupIP(host)
	if err != nil {
		return map[string]any{
			"valid": false, "grade": "invalid", "sni": primary, "server_names": snis,
			"dest": dest, "passed_count": 0, "total_count": len(snis),
			"passed_snis": []string{}, "failed_snis": snis, "items": []any{}, "warnings": []string{},
			"summary": fmt.Sprintf("回落目标 %s DNS 解析失败: %v", dest, err),
		}
	}
	var pubIPs []net.IP
	for _, ip := range ips {
		if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
			continue
		}
		if v4 := ip.To4(); v4 != nil && v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
			continue
		}
		pubIPs = append(pubIPs, ip)
	}
	if len(pubIPs) == 0 {
		return map[string]any{
			"valid": false, "grade": "local", "sni": primary, "server_names": snis,
			"dest": dest, "passed_count": 0, "total_count": len(snis),
			"passed_snis": []string{}, "failed_snis": snis, "items": []any{},
			"warnings": []string{"内网/本机回落目标无法从主控端远程验证"},
			"summary":  "目标解析为本机/内网地址，已拦截 SSRF 探测",
		}
	}
	if timeout <= 0 {
		timeout = 4 * time.Second
	}

	probeOne := func(sni string) map[string]any {
		addr := net.JoinHostPort(pubIPs[0].String(), strconv.Itoa(port))
		t0 := time.Now()
		dialer := &net.Dialer{Timeout: timeout}
		certValid := true
		certErr := ""
		conn, err := tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{
			ServerName: sni,
			NextProtos: []string{"h2", "http/1.1"},
		})
		if err != nil {
			certValid = false
			certErr = err.Error()
			conn, err = tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{
				ServerName:         sni,
				NextProtos:         []string{"h2", "http/1.1"},
				InsecureSkipVerify: true,
			})
			if err != nil {
				return map[string]any{
					"valid": false, "grade": "invalid", "sni": sni, "dest": dest,
					"tls_version": "", "alpn": "", "cipher": "", "rtt_ms": nil,
					"cert_valid": false, "cert_issuer": "", "cert_days_left": nil,
					"is_cloudflare": false, "warnings": []string{certErr},
					"summary": fmt.Sprintf("TCP/TLS 握手失败: %v", err),
				}
			}
		}
		defer conn.Close()
		rtt := int(time.Since(t0).Milliseconds())
		cs := conn.ConnectionState()
		tlsVer := "unknown"
		switch cs.Version {
		case tls.VersionTLS13:
			tlsVer = "TLSv1.3"
		case tls.VersionTLS12:
			tlsVer = "TLSv1.2"
		}
		alpn := cs.NegotiatedProtocol
		cipher := tls.CipherSuiteName(cs.CipherSuite)
		issuer := ""
		var daysLeft any = nil
		isCF := false
		if len(cs.PeerCertificates) > 0 {
			c := cs.PeerCertificates[0]
			issuer = strings.Join(c.Issuer.Organization, " / ")
			if issuer == "" {
				issuer = c.Issuer.CommonName
			}
			d := int(time.Until(c.NotAfter).Hours() / 24)
			if d < 0 {
				d = 0
			}
			daysLeft = d
			isCF = strings.Contains(strings.ToLower(issuer), "cloudflare")
		}
		var warns []string
		if !certValid {
			warns = append(warns, "证书不受信任或域名与 dest 不匹配 ("+certErr+")")
		}
		if tlsVer != "TLSv1.3" {
			warns = append(warns, "仅协商到 "+tlsVer+"，REALITY 强制要求 TLS 1.3")
		}
		if alpn != "h2" {
			warns = append(warns, fmt.Sprintf("未协商到 HTTP/2 (ALPN=%s)", alpn))
		}
		if isCF {
			warns = append(warns, "检测到 Cloudflare 证书特征，建议改用非 CF 站点")
		}
		valid := certValid && tlsVer == "TLSv1.3"
		grade := "excellent"
		summary := fmt.Sprintf("验证通过 · %s + H2 · %dms", tlsVer, rtt)
		if !valid {
			grade = "invalid"
			if len(warns) > 0 {
				summary = "不可用于 REALITY · " + warns[0]
			}
		} else if len(warns) > 0 {
			grade = "warn"
			summary = fmt.Sprintf("基本可用(有提醒) · %s / %s · %dms", tlsVer, alpn, rtt)
		}
		return map[string]any{
			"valid": valid, "grade": grade, "sni": sni, "dest": dest,
			"tls_version": tlsVer, "alpn": alpn, "cipher": cipher, "rtt_ms": rtt,
			"cert_valid": certValid, "cert_issuer": issuer, "cert_days_left": daysLeft,
			"is_cloudflare": isCF, "warnings": warns, "summary": summary,
		}
	}

	items := make([]map[string]any, len(snis))
	var wg sync.WaitGroup
	for i, s := range snis {
		wg.Add(1)
		go func(idx int, sni string) {
			defer wg.Done()
			items[idx] = probeOne(sni)
		}(i, s)
	}
	wg.Wait()

	var passedSNIs, failedSNIs, mergedWarns []string
	for _, it := range items {
		if ok, _ := it["valid"].(bool); ok {
			passedSNIs = append(passedSNIs, it["sni"].(string))
		} else {
			failedSNIs = append(failedSNIs, it["sni"].(string))
		}
		if ws, ok := it["warnings"].([]string); ok {
			for _, w := range ws {
				mergedWarns = append(mergedWarns, fmt.Sprintf("[%s] %s", it["sni"], w))
			}
		}
	}
	valid := len(passedSNIs) > 0
	grade := "invalid"
	summary := fmt.Sprintf("全部 %d 个 SNI 均未通过验证（目标 %s）", len(snis), dest)
	if len(passedSNIs) == len(snis) {
		grade = "excellent"
		summary = fmt.Sprintf("全部 %d/%d 个 SNI 验证通过 · TLSv1.3 + H2", len(passedSNIs), len(snis))
	} else if valid {
		grade = "warn"
		summary = fmt.Sprintf("%d/%d 个 SNI 验证通过，%d 个不可用", len(passedSNIs), len(snis), len(failedSNIs))
	}
	prim := items[0]
	return map[string]any{
		"valid": valid, "grade": grade, "sni": primary, "server_names": snis, "dest": dest,
		"tls_version": prim["tls_version"], "alpn": prim["alpn"], "cipher": prim["cipher"], "rtt_ms": prim["rtt_ms"],
		"cert_valid": len(failedSNIs) == 0, "cert_issuer": prim["cert_issuer"], "cert_days_left": prim["cert_days_left"],
		"is_cloudflare": prim["is_cloudflare"], "passed_count": len(passedSNIs), "total_count": len(snis),
		"passed_snis": passedSNIs, "failed_snis": failedSNIs, "items": items,
		"warnings": mergedWarns, "summary": summary,
	}
}

func ParseAgentHealth(raw string) map[string]any {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var m map[string]any
	if json.Unmarshal([]byte(raw), &m) == nil {
		return m
	}
	return nil
}

func ParseLastProbe(raw string) map[string]any {
	return ParseAgentHealth(raw)
}

func ComputeHeartbeatAgeSec(n models.Node, nowTS float64) *int {
	if n.LastHeartbeatTS > 0 {
		age := int(nowTS - n.LastHeartbeatTS)
		if age < 0 {
			age = 0
		}
		return &age
	}
	hb := strings.TrimSpace(n.LastHeartbeat)
	if hb == "" || strings.Contains(hb, "等待") || strings.Contains(hb, "下线") {
		return nil
	}
	if t, err := time.ParseInLocation("2006-01-02 15:04:05", hb, time.Local); err == nil {
		age := int(nowTS - float64(t.Unix()))
		if age < 0 {
			age = 0
		}
		return &age
	}
	return nil
}

func EvaluateNodeSubHealth(n models.Node, nowTS float64) (bool, string, string) {
	if n.Status != 1 {
		return false, "disabled", "节点已被管理员停用"
	}
	if n.IsApproved != 1 {
		return false, "pending", "节点尚未审批通过"
	}
	age := ComputeHeartbeatAgeSec(n, nowTS)
	if age == nil {
		return false, "heartbeat_lost", "节点尚未上报有效心跳"
	}
	if *age > HeartbeatOnlineSec {
		return false, "heartbeat_lost", fmt.Sprintf("节点心跳超时 (%d秒未响应)", *age)
	}
	coreLabel := "Xray"
	if strings.EqualFold(n.CoreType, "singbox") {
		coreLabel = "Sing-box"
	}
	if ah := ParseAgentHealth(n.AgentHealth); ah != nil {
		if v, ok := ah["xray_alive"].(bool); ok && !v {
			return false, "xray_unhealthy", fmt.Sprintf("节点自检上报 %s 进程未运行", coreLabel)
		}
		if v, ok := ah["core_alive"].(bool); ok && !v {
			return false, "xray_unhealthy", fmt.Sprintf("节点自检上报 %s 进程未运行", coreLabel)
		}
		if v, ok := ah["port_ready"].(bool); ok && !v {
			return false, "xray_unhealthy", "节点自检上报代理监听端口未就绪"
		}
		if n.NetMode == "reverse_wss" {
			if v, ok := ah["tunnel_connected"].(bool); ok && !v {
				return false, "tunnel_disconnected", "节点自检上报 WSS 反向隧道未连接"
			}
		}
	}
	if n.NetMode == "reverse_wss" && strings.EqualFold(n.TunnelStatus, "disconnected") {
		return false, "tunnel_disconnected", "WSS 反向隧道已断开"
	}
	if lp := ParseLastProbe(n.LastProbe); lp != nil {
		if healthy, ok := lp["healthy"].(bool); ok && !healthy {
			code, _ := lp["status_code"].(string)
			if code == "" {
				code = "offline"
			}
			pts, _ := lp["ts"].(float64)
			if recoverable[code] && n.LastHeartbeatTS > pts {
				return true, "online", "正常"
			}
			reason, _ := lp["reason"].(string)
			if reason == "" {
				reason = "手动测活未通过"
			}
			return false, code, "手动测活异常：" + reason
		}
	}
	return true, "online", "正常"
}

func adminCacheKeyFor(u, secret string) string {
	mac := hmac.New(sha256.New, adminCacheKey)
	_, _ = mac.Write([]byte(strings.ToLower(u)))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(secret))
	return hex.EncodeToString(mac.Sum(nil))
}

func extractAdminHeaderToken(r *http.Request) string {
	if r == nil {
		return ""
	}
	if tok := strings.TrimSpace(r.Header.Get("X-User-Token")); tok != "" {
		return tok
	}
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	}
	return ""
}

func CheckAdmin(r *http.Request, u, p string) bool {
	u = strings.TrimSpace(u)
	hdrToken := extractAdminHeaderToken(r)
	if u == "" || (p == "" && hdrToken == "") {
		return false
	}
	ip := security.GetClientIP(r)
	wl := security.IsWhitelistedIP(ip)
	if ip != "" && !wl {
		if banned, _, _ := security.CheckIPBan(ip); banned {
			return false
		}
	}
	cacheSecret := p
	if cacheSecret == "" {
		cacheSecret = "tok:" + hdrToken
	}
	cacheKey := adminCacheKeyFor(u, cacheSecret)
	now := time.Now()
	adminAuthMu.RLock()
	if exp, hit := adminAuthCache[cacheKey]; hit && now.Before(exp) {
		adminAuthMu.RUnlock()
		return true
	}
	adminAuthMu.RUnlock()

	failKey := ""
	if ip != "" && !wl {
		failKey = "rl:admin_auth_fail:" + ip
		if raw, ok := cache.Get().Get(failKey); ok {
			if n, err := strconv.Atoi(raw); err == nil && n >= 20 {
				return false
			}
		}
	}
	d := db.Get().DB()
	if d == nil {
		return false
	}
	var uid int64
	var uname, role, storedHash string
	err := d.QueryRow("SELECT id, username, role, password_hash FROM users WHERE (username = ? OR email = ?) AND status = 1 LIMIT 1", u, u).Scan(&uid, &uname, &role, &storedHash)
	ok := false
	if err == nil && role == "admin" {
		if hdrToken != "" && VerifyUserToken(hdrToken, uname, storedHash) {
			ok = true
		} else if p != "" {
			matched, needsUpgrade := db.VerifyPwd(p, storedHash)
			if matched {
				ok = true
				if needsUpgrade {
					_, _ = d.Exec("UPDATE users SET password_hash = ? WHERE id = ?", db.HashPwd(p), uid)
				}
			}
		}
	}
	if ok {
		adminAuthMu.Lock()
		if len(adminAuthCache) > 128 {
			for k, exp := range adminAuthCache {
				if now.After(exp) {
					delete(adminAuthCache, k)
				}
			}
		}
		adminAuthCache[cacheKey] = now.Add(15 * time.Second)
		adminAuthMu.Unlock()
	}
	if failKey != "" {
		if ok {
			cache.Get().Delete(failKey)
		} else {
			fails := cache.Get().IncrWithTTL(failKey, 600)
			if fails >= 20 {
				security.BanIP(ip, 1800, "后台管理接口高频鉴权失败")
			}
		}
	}
	return ok
}

// InvalidateAdminAuthCache clears all cached admin verification entries immediately.
func InvalidateAdminAuthCache() {
	adminAuthMu.Lock()
	clear(adminAuthCache)
	adminAuthMu.Unlock()
}

var (
	sessionSecretMu  sync.Mutex
	sessionSecretVal string
)

func getUserSessionSecret() string {
	sessionSecretMu.Lock()
	defer sessionSecretMu.Unlock()
	if sessionSecretVal != "" {
		return sessionSecretVal
	}
	sec := strings.TrimSpace(db.Get().GetSetting("user_session_secret", ""))
	if len(sec) < 32 {
		sec = db.RandHex(32)
		db.Get().SetSetting("user_session_secret", sec)
	}
	sessionSecretVal = sec
	return sec
}

func pwdHashFingerprint(pwdHash string) string {
	sum := sha256.Sum256([]byte(pwdHash))
	return hex.EncodeToString(sum[:8])
}

// IssueUserToken returns a signed, stateless 7-day user session token bound to the user's current password hash.
func IssueUserToken(username, pwdHash string) string {
	u := strings.ToLower(strings.TrimSpace(username))
	if u == "" || pwdHash == "" {
		return ""
	}
	expHex := strconv.FormatInt(time.Now().Add(7*24*time.Hour).Unix(), 16)
	payload := u + "|" + pwdHashFingerprint(pwdHash) + "|" + expHex
	mac := hmac.New(sha256.New, []byte(getUserSessionSecret()))
	_, _ = mac.Write([]byte(payload))
	sigHex := hex.EncodeToString(mac.Sum(nil))
	return "v1." + expHex + "." + sigHex
}

// VerifyUserToken validates the token signature, expiration, and binding to the user's active password hash.
func VerifyUserToken(token, username, pwdHash string) bool {
	token = strings.TrimSpace(token)
	u := strings.ToLower(strings.TrimSpace(username))
	if token == "" || u == "" || pwdHash == "" {
		return false
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != "v1" {
		return false
	}
	expUnix, err := strconv.ParseInt(parts[1], 16, 64)
	if err != nil || time.Now().Unix() > expUnix {
		return false
	}
	gotSig, err := hex.DecodeString(parts[2])
	if err != nil || len(gotSig) != sha256.Size {
		return false
	}
	payload := u + "|" + pwdHashFingerprint(pwdHash) + "|" + parts[1]
	mac := hmac.New(sha256.New, []byte(getUserSessionSecret()))
	_, _ = mac.Write([]byte(payload))
	wantSig := mac.Sum(nil)
	return hmac.Equal(gotSig, wantSig)
}

func IsUserAllowedForNode(u models.User, n models.Node) bool {
	if n.Status != 1 {
		return false
	}
	if n.AllowAll == 1 {
		return true
	}
	uGrp := strings.ToLower(strings.TrimSpace(u.UserGroup))
	if uGrp == "" {
		uGrp = "default"
	}
	for _, g := range splitRe.Split(n.AllowedGroups, -1) {
		g = strings.ToLower(strings.TrimSpace(g))
		if g != "" && g == uGrp {
			return true
		}
	}
	un := strings.ToLower(strings.TrimSpace(u.Username))
	em := strings.ToLower(strings.TrimSpace(u.Email))
	for _, a := range splitRe.Split(n.AllowedUsers, -1) {
		a = strings.ToLower(strings.TrimSpace(a))
		if a != "" && (a == un || a == em) {
			return true
		}
	}
	return strings.EqualFold(u.Role, "admin")
}

func IsUserQuotaAndTimeValid(u models.User, nowStr string) bool {
	if u.Status != 1 || u.IsVerified != 1 {
		return false
	}
	if u.TrafficLimitMB > 0 && u.UsedMB >= float64(u.TrafficLimitMB) {
		return false
	}
	exp := strings.TrimSpace(u.ExpireDate)
	if exp != "" && !strings.HasPrefix(exp, "2099") {
		if nowStr == "" {
			nowStr = time.Now().Format("2006-01-02 15:04:05")
		}
		if exp < nowStr {
			return false
		}
	}
	return true
}

// ComputeUserEffectiveStatus computes real-time user availability status from account flags, quota, and expiration.
func ComputeUserEffectiveStatus(u models.User, nowStr string) (isOverQuota bool, isExpired bool, effectiveStatus string) {
	isOverQuota = u.TrafficLimitMB > 0 && u.UsedMB >= float64(u.TrafficLimitMB)
	exp := strings.TrimSpace(u.ExpireDate)
	if exp != "" && !strings.HasPrefix(exp, "2099") {
		if nowStr == "" {
			nowStr = time.Now().Format("2006-01-02 15:04:05")
		}
		if exp < nowStr {
			isExpired = true
		}
	}
	switch {
	case u.Status != 1:
		effectiveStatus = "banned"
	case u.IsVerified != 1:
		effectiveStatus = "unverified"
	case isOverQuota:
		effectiveStatus = "over_quota"
	case isExpired:
		effectiveStatus = "expired"
	default:
		effectiveStatus = "active"
	}
	return
}

// ExpireDateToUnix converts a stored expire_date string into Unix seconds for Subscription-Userinfo headers (0 for lifetime/empty).
func ExpireDateToUnix(raw string) int64 {
	s := strings.TrimSpace(raw)
	if s == "" || strings.HasPrefix(s, "2099") {
		return 0
	}
	layouts := []string{
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t.Unix()
		}
	}
	return 0
}

func NormalizeExpireDate(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || strings.HasPrefix(s, "2099") {
		return "2099-12-31 23:59:59"
	}
	r := strings.NewReplacer(".", "-", "/", "-", "_", "-", "年", "-", "月", "-", "份", "-", "日", "")
	s = r.Replace(s)
	m := expireDateRe.FindStringSubmatch(s)
	if len(m) < 4 {
		return time.Now().Add(30 * 24 * time.Hour).Format("2006-01-02 15:04:05")
	}
	y, _ := strconv.Atoi(m[1])
	mo, _ := strconv.Atoi(m[2])
	da, _ := strconv.Atoi(m[3])
	if mo < 1 {
		mo = 1
	} else if mo > 12 {
		mo = 12
	}
	maxDay := time.Date(y, time.Month(mo)+1, 0, 0, 0, 0, 0, time.Local).Day()
	if da < 1 {
		da = 1
	} else if da > maxDay {
		da = maxDay
	}
	hh, mm, ss := 23, 59, 59
	if m[4] != "" {
		hh, _ = strconv.Atoi(m[4])
		mm, _ = strconv.Atoi(m[5])
		ss, _ = strconv.Atoi(m[6])
	}
	return fmt.Sprintf("%04d-%02d-%02d %02d:%02d:%02d", y, mo, da, hh, mm, ss)
}

func GetNodeSNIs(n models.Node) []string {
	raw := n.ServerNames
	if strings.TrimSpace(raw) == "" {
		raw = n.SNI
	}
	if strings.TrimSpace(raw) == "" {
		raw = DefaultRealitySNI
	}
	seen := map[string]bool{}
	var out []string
	for _, p := range splitRe.Split(raw, -1) {
		c := strings.Split(strings.TrimSpace(p), ":")[0]
		if c != "" && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return []string{DefaultRealitySNI}
	}
	return out
}

func PickNodeSNI(n models.Node, forcedSNI string) string {
	snis := GetNodeSNIs(n)
	if strings.EqualFold(n.CoreType, "singbox") {
		return snis[0]
	}
	if forcedSNI != "" {
		for _, s := range snis {
			if s == forcedSNI {
				return forcedSNI
			}
		}
	}
	return snis[randIdx(len(snis))]
}

func ExtractHostAndPort(raw string, defHost string, defPort int) (string, int) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return defHost, defPort
	}
	if strings.HasPrefix(s, "[") {
		if end := strings.Index(s, "]"); end >= 0 {
			hp := s[:end+1]
			rest := strings.TrimSpace(s[end+1:])
			if strings.HasPrefix(rest, ":") {
				if p, err := strconv.Atoi(rest[1:]); err == nil && p > 0 {
					return hp, p
				}
			}
			return hp, defPort
		}
	}
	if strings.Count(s, ":") == 1 {
		h, pStr, _ := strings.Cut(s, ":")
		if p, err := strconv.Atoi(pStr); err == nil && p > 0 {
			if h == "" {
				h = defHost
			}
			return h, p
		}
		return h, defPort
	}
	if strings.Contains(s, ":") {
		return "[" + s + "]", defPort
	}
	return s, defPort
}

func ResolvePublicEndpoint(r *http.Request) (host string, port int, baseURL string) {
	cfg := config.Get()
	if cfg.PublicURL != "" {
		if u, err := url.Parse(cfg.PublicURL); err == nil {
			scheme := u.Scheme
			if scheme == "" {
				scheme = "https"
			}
			defP := 443
			if scheme == "http" {
				defP = 80
			}
			host, port = ExtractHostAndPort(u.Host, "hub.example.com", defP)
			if cfg.PublicPort > 0 {
				port = cfg.PublicPort
			}
			if (scheme == "https" && port == 443) || (scheme == "http" && port == 80) {
				return host, port, fmt.Sprintf("%s://%s", scheme, host)
			}
			return host, port, fmt.Sprintf("%s://%s:%d", scheme, host, port)
		}
	}
	scheme := "https"
	if r != nil {
		if fp := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); fp != "" {
			scheme = strings.Split(fp, ",")[0]
		} else if r.TLS == nil && !cfg.SSLEnable {
			scheme = "http"
		}
	}
	defP := 443
	if scheme == "http" {
		defP = 80
	}
	rawHost := ""
	if r != nil {
		rawHost = r.Host
		if fh := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); fh != "" {
			rawHost = strings.TrimSpace(strings.Split(fh, ",")[0])
		}
		if fp := strings.TrimSpace(r.Header.Get("X-Forwarded-Port")); fp != "" {
			if p, err := strconv.Atoi(strings.TrimSpace(strings.Split(fp, ",")[0])); err == nil && p > 0 {
				defP = p
			}
		}
	}
	host, port = ExtractHostAndPort(rawHost, "hub.example.com", defP)
	if cfg.PublicPort > 0 {
		port = cfg.PublicPort
	}
	if (scheme == "https" && port == 443) || (scheme == "http" && port == 80) {
		return host, port, fmt.Sprintf("%s://%s", scheme, host)
	}
	return host, port, fmt.Sprintf("%s://%s:%d", scheme, host, port)
}

func FormatHostLiteral(raw string) string {
	h := strings.TrimSpace(raw)
	if strings.Contains(h, ":") && !strings.HasPrefix(h, "[") {
		return "[" + h + "]"
	}
	return h
}

func NormalizeHy2Mport(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	r := strings.NewReplacer("，", ",", ";", ",", " ", "")
	s = r.Replace(s)
	var parts []string
	for _, part := range strings.Split(s, ",") {
		if part == "" {
			continue
		}
		if strings.Contains(part, "-") {
			segs := strings.Split(part, "-")
			if len(segs) != 2 {
				return ""
			}
			p1, err1 := strconv.Atoi(segs[0])
			p2, err2 := strconv.Atoi(segs[1])
			if err1 != nil || err2 != nil || p1 < 1 || p2 > 65535 || p1 >= p2 {
				return ""
			}
			parts = append(parts, fmt.Sprintf("%d-%d", p1, p2))
		} else {
			p, err := strconv.Atoi(part)
			if err != nil || p < 1 || p > 65535 {
				return ""
			}
			parts = append(parts, strconv.Itoa(p))
		}
	}
	res := strings.Join(parts, ",")
	if len(res) > 128 {
		res = res[:128]
	}
	return res
}

func BuildNodeLink(uuidStr string, n models.Node, remark, chosenSNI, hubDomain string, hubPort int) string {
	if n.NetMode == "reverse_wss" {
		defP := 443
		if config.Get().PublicPort > 0 {
			defP = config.Get().PublicPort
		}
		h, p := ExtractHostAndPort(hubDomain, "hub.example.com", defP)
		if hubPort > 0 {
			p = hubPort
		}
		wsPath := url.QueryEscape("/api/tunnel/bridge/" + n.NodeID)
		return fmt.Sprintf("vless://%s@%s:%d?security=tls&encryption=none&headerType=none&type=ws&host=%s&path=%s&sni=%s#%s",
			uuidStr, h, p, h, wsPath, h, url.QueryEscape(remark+" [WSS反穿]"))
	}
	sni := PickNodeSNI(n, chosenSNI)
	cleanSNI := strings.Split(sni, ":")[0]
	return fmt.Sprintf("vless://%s@%s:%d?security=reality&encryption=none&pbk=%s&headerType=none&fp=chrome&type=tcp&flow=xtls-rprx-vision&sni=%s&sid=%s#%s",
		uuidStr, FormatHostLiteral(n.IP), n.Port, n.PBK, cleanSNI, n.SID, url.QueryEscape(remark))
}

func BuildHy2Link(uuidStr string, n models.Node, remark string) string {
	if n.NetMode == "reverse_wss" {
		return ""
	}
	core := strings.ToLower(strings.TrimSpace(n.CoreType))
	if core == "" {
		core = "xray"
	}
	if core != "xray" && core != "singbox" {
		return ""
	}
	if n.Hy2Enabled != 1 || n.Hy2Port <= 0 || n.Hy2Port > 65535 {
		return ""
	}
	if ah := ParseAgentHealth(n.AgentHealth); ah != nil {
		if ready, ok := ah["hy2_ready"].(bool); ok && !ready {
			return ""
		}
	}
	if strings.TrimSpace(n.IP) == "" {
		return ""
	}
	snis := GetNodeSNIs(n)
	hy2SNI := strings.TrimSpace(n.Hy2SNI)
	if hy2SNI == "" {
		hy2SNI = snis[0]
	}
	insecure := 0
	if n.Hy2Insecure != 0 {
		insecure = 1
	}
	pin := strings.ToLower(nonHexRe.ReplaceAllString(n.Hy2CertSHA256, ""))
	mport := NormalizeHy2Mport(n.Hy2Mport)

	q := []string{"sni=" + url.QueryEscape(hy2SNI)}
	if mport != "" {
		q = append(q, "mport="+mport)
	}
	if insecure == 1 && len(pin) == 64 {
		q = append(q, "pinSHA256="+pin, "insecure=0")
	} else {
		q = append(q, fmt.Sprintf("insecure=%d", insecure))
	}
	return fmt.Sprintf("hysteria2://%s@%s:%d?%s#%s",
		uuidStr, FormatHostLiteral(n.IP), n.Hy2Port, strings.Join(q, "&"), url.QueryEscape(remark+" [Hy2-UDP]"))
}

func EnrichNodeMap(n models.Node, nowTS float64) map[string]any {
	subOK, subCode, subReason := EvaluateNodeSubHealth(n, nowTS)
	if subOK {
		subReason = ""
	}
	return map[string]any{
		"id": n.ID, "node_id": n.NodeID, "node_key": n.NodeKey, "pending_key": n.PendingKey,
		"name": n.Name, "ip": n.IP, "port": n.Port, "dest": n.Dest, "sni": n.SNI,
		"server_names": n.ServerNames, "pbk": n.PBK, "sid": n.SID, "status": n.Status,
		"last_heartbeat": n.LastHeartbeat, "allow_all": n.AllowAll, "allowed_groups": n.AllowedGroups,
		"allowed_users": n.AllowedUsers, "is_approved": n.IsApproved, "node_public_key": n.NodePublicKey,
		"key_lock_status": n.KeyLockStatus, "net_mode": n.NetMode, "tunnel_uuid": n.TunnelUUID,
		"tunnel_status": n.TunnelStatus, "last_heartbeat_ts": n.LastHeartbeatTS,
		"agent_health": n.AgentHealth, "last_probe": n.LastProbe,
		"core_type": n.CoreType, "hy2_enabled": n.Hy2Enabled, "hy2_port": n.Hy2Port,
		"hy2_sni": n.Hy2SNI, "hy2_insecure": n.Hy2Insecure, "hy2_cert_sha256": n.Hy2CertSHA256,
		"hy2_mport": n.Hy2Mport, "block_cn": n.BlockCN,
		"cn_block_apps": n.CNBlockApps, "cn_block_domains": n.CNBlockDomains,
		"heartbeat_age_sec":  ComputeHeartbeatAgeSec(n, nowTS),
		"agent_health_info":  ParseAgentHealth(n.AgentHealth),
		"last_probe_info":    ParseLastProbe(n.LastProbe),
		"sub_eligible":       subOK,
		"sub_status_code":    subCode,
		"sub_exclude_reason": subReason,
	}
}
