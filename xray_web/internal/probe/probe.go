package probe

import (
	"bufio"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"wimotek/hub-go/internal/config"
)

type EndpointResult struct {
	Host      string   `json:"host"`
	Port      int      `json:"port"`
	Reachable bool     `json:"reachable"`
	LatencyMs *float64 `json:"latency_ms"`
	Error     string   `json:"error,omitempty"`
}

type DetectionResult struct {
	NetworkMode         string          `json:"network_mode"`
	NetworkProfile      string          `json:"network_profile"`
	IPv4Reachable       bool            `json:"ipv4_reachable"`
	IPv6Reachable       bool            `json:"ipv6_reachable"`
	IPv4                *EndpointResult `json:"ipv4,omitempty"`
	IPv6                *EndpointResult `json:"ipv6,omitempty"`
	RecommendedEndpoint string          `json:"recommended_endpoint,omitempty"`
}

type JoinTokenClaims struct {
	NodeGroup string `json:"node_group"`
	NodeUUID  string `json:"node_uuid,omitempty"`
	Exp       int64  `json:"exp"`
	JTI       string `json:"jti"`
}

type Service struct {
	mu        sync.Mutex
	secret    []byte
	usedJTIs  map[string]int64
	auditPath string
}

var (
	global *Service
	once   sync.Once
)

func Get() *Service {
	once.Do(func() {
		dir := filepath.Join(config.Get().DataDir, "edge_agent_data")
		_ = os.MkdirAll(dir, 0o755)
		keyPath := filepath.Join(dir, "master_secret.key")
		var sec []byte
		if b, err := os.ReadFile(keyPath); err == nil && len(strings.TrimSpace(string(b))) >= 16 {
			sec = []byte(strings.TrimSpace(string(b)))
		} else {
			sec = make([]byte, 32)
			_, _ = rand.Read(sec)
			_ = os.WriteFile(keyPath, sec, 0o600)
		}
		global = &Service{
			secret:    sec,
			usedJTIs:  map[string]int64{},
			auditPath: filepath.Join(dir, "audit.jsonl"),
		}
	})
	return global
}

func IsPublicIP(ipStr string) bool {
	ip := net.ParseIP(strings.Trim(strings.TrimSpace(ipStr), "[]"))
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsPrivate() {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		if v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
			return false
		}
	}
	return true
}

func (s *Service) IssueToken(nodeGroup string, ttlSeconds int, nodeUUID, _ string) string {
	if ttlSeconds <= 0 {
		ttlSeconds = 600
	}
	if ttlSeconds > 86400 {
		ttlSeconds = 86400
	}
	// Compact 40-char base64url HMAC-signed single-use token (30 raw bytes: 4B exp + 10B jti + 16B mac)
	raw := make([]byte, 30)
	exp := uint32(time.Now().Unix() + int64(ttlSeconds))
	binary.BigEndian.PutUint32(raw[:4], exp)
	_, _ = rand.Read(raw[4:14])
	mac := hmac.New(sha256.New, s.secret)
	mac.Write(raw[:14])
	mac.Write([]byte(nodeGroup))
	if nodeUUID != "" {
		mac.Write([]byte(":" + nodeUUID))
	}
	copy(raw[14:], mac.Sum(nil)[:16])
	return base64.RawURLEncoding.EncodeToString(raw)
}

func (s *Service) VerifyToken(token, _, nodeUUID string) *JoinTokenClaims {
	token = strings.TrimSpace(token)
	if len(token) != 40 {
		return nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) != 30 {
		return nil
	}
	exp := int64(binary.BigEndian.Uint32(raw[:4]))
	now := time.Now().Unix()
	if exp < now {
		return nil
	}
	jti := base64.RawURLEncoding.EncodeToString(raw[4:14])
	// Verify HMAC against wildcard ("default","") or node-bound (default,nodeUUID)
	ok := false
	for _, pair := range [][2]string{{"default", ""}, {"default", nodeUUID}} {
		mac := hmac.New(sha256.New, s.secret)
		mac.Write(raw[:14])
		mac.Write([]byte(pair[0]))
		if pair[1] != "" {
			mac.Write([]byte(":" + pair[1]))
		}
		if hmac.Equal(raw[14:], mac.Sum(nil)[:16]) {
			ok = true
			break
		}
	}
	if !ok {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, e := range s.usedJTIs {
		if e < now {
			delete(s.usedJTIs, k)
		}
	}
	if _, used := s.usedJTIs[jti]; used {
		return nil
	}
	s.usedJTIs[jti] = exp
	return &JoinTokenClaims{NodeGroup: "default", NodeUUID: nodeUUID, Exp: exp, JTI: jti}
}

func resolveSafeDialHost(clean string, allowNonPublic bool) (string, string) {
	if ip := net.ParseIP(clean); ip != nil {
		if !allowNonPublic && !IsPublicIP(ip.String()) {
			return "", "non-public ip skipped"
		}
		return ip.String(), ""
	}
	addrs, err := net.LookupIP(clean)
	if err != nil || len(addrs) == 0 {
		return "", "dns lookup failed"
	}
	var chosen net.IP
	for _, a := range addrs {
		if !allowNonPublic && !IsPublicIP(a.String()) {
			return "", "hostname resolved to non-public ip"
		}
		if chosen == nil || (chosen.To4() == nil && a.To4() != nil) {
			chosen = a
		}
	}
	if chosen == nil {
		return "", "no valid resolved address"
	}
	return chosen.String(), ""
}

func probeTCP(host string, port int, timeout time.Duration, allowNonPublic bool) *EndpointResult {
	clean := strings.Trim(strings.TrimSpace(host), "[]")
	res := &EndpointResult{Host: clean, Port: port}
	if clean == "" || port <= 0 || port > 65535 {
		res.Error = "invalid endpoint"
		return res
	}
	dialHost, errMsg := resolveSafeDialHost(clean, allowNonPublic)
	if errMsg != "" {
		res.Error = errMsg
		return res
	}
	t0 := time.Now()
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(dialHost, strconv.Itoa(port)), timeout)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	_ = conn.Close()
	lat := float64(time.Since(t0).Microseconds()) / 1000.0
	lat = float64(int(lat*10+0.5)) / 10.0
	res.Reachable = true
	res.LatencyMs = &lat
	return res
}

func (s *Service) ProbeNodeNetwork(v4 string, v4Port int, v6 string, v6Port int, preferredMode, remoteAddr string) (string, string, DetectionResult) {
	cfg := config.Get()
	timeout := time.Duration(cfg.EdgeProbeTimeoutSec * float64(time.Second))
	if timeout < 500*time.Millisecond {
		timeout = 2 * time.Second
	}

	v4 = strings.TrimSpace(v4)
	v6 = strings.Trim(strings.TrimSpace(v6), "[]")
	if v4 == "" && v6 == "" && IsPublicIP(remoteAddr) {
		ip := net.ParseIP(strings.Trim(remoteAddr, "[]"))
		if ip != nil && ip.To4() == nil {
			v6 = ip.String()
			if v6Port <= 0 {
				v6Port = v4Port
			}
		} else if ip != nil {
			v4 = ip.String()
			if v4Port <= 0 {
				v4Port = v6Port
			}
		}
	}
	if v4Port <= 0 {
		v4Port = 443
	}
	if v6Port <= 0 {
		v6Port = 443
	}

	var det DetectionResult
	pref := strings.ToLower(strings.TrimSpace(preferredMode))
	if pref == "reverse_wss" {
		det.NetworkMode = "reverse_tunnel"
		det.NetworkProfile = "reverse_wss"
		best := v4
		if best == "" {
			best = v6
		}
		if best == "" {
			best = remoteAddr
		}
		return "reverse_wss", best, det
	}

	var wg sync.WaitGroup
	if v4 != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			det.IPv4 = probeTCP(v4, v4Port, timeout, cfg.EdgeAllowNonPublic)
			det.IPv4Reachable = det.IPv4.Reachable
		}()
	}
	if v6 != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			det.IPv6 = probeTCP(v6, v6Port, timeout, cfg.EdgeAllowNonPublic)
			det.IPv6Reachable = det.IPv6.Reachable
		}()
	}
	wg.Wait()

	bestIP := ""
	switch {
	case det.IPv4Reachable && det.IPv6Reachable:
		det.NetworkMode = "direct_dual"
		det.NetworkProfile = "dual_stack"
		if det.IPv6.LatencyMs != nil && det.IPv4.LatencyMs != nil && *det.IPv6.LatencyMs < *det.IPv4.LatencyMs {
			bestIP = det.IPv6.Host
			det.RecommendedEndpoint = net.JoinHostPort(det.IPv6.Host, strconv.Itoa(v6Port))
		} else {
			bestIP = det.IPv4.Host
			det.RecommendedEndpoint = net.JoinHostPort(det.IPv4.Host, strconv.Itoa(v4Port))
		}
	case det.IPv4Reachable:
		det.NetworkMode = "direct_ipv4"
		det.NetworkProfile = "ipv4_only"
		bestIP = det.IPv4.Host
		det.RecommendedEndpoint = net.JoinHostPort(det.IPv4.Host, strconv.Itoa(v4Port))
	case det.IPv6Reachable:
		det.NetworkMode = "direct_ipv6"
		det.NetworkProfile = "ipv6_only"
		bestIP = det.IPv6.Host
		det.RecommendedEndpoint = net.JoinHostPort(det.IPv6.Host, strconv.Itoa(v6Port))
	default:
		if pref == "direct" {
			det.NetworkMode = "direct_ipv4"
			det.NetworkProfile = "forced_direct"
		} else {
			det.NetworkMode = "reverse_tunnel"
			det.NetworkProfile = "nat4_reverse"
		}
		if v4 != "" {
			bestIP = v4
		} else if v6 != "" {
			bestIP = v6
		} else {
			bestIP = remoteAddr
		}
	}

	xrayMode := "direct"
	if det.NetworkMode == "reverse_tunnel" {
		xrayMode = "reverse_wss"
	}
	s.LogEvent("network_detected", map[string]any{
		"network_mode":   det.NetworkMode,
		"xray_net_mode":  xrayMode,
		"ipv4_reachable": det.IPv4Reachable,
		"ipv6_reachable": det.IPv6Reachable,
		"best_ip":        bestIP,
	})
	return xrayMode, bestIP, det
}

func (s *Service) ProbeHostEndpoint(host string, port int) (bool, *float64, DetectionResult) {
	clean := strings.Trim(strings.TrimSpace(host), "[]")
	var v4, v6 string
	if clean != "" && clean != "0.0.0.0" {
		if ip := net.ParseIP(clean); ip != nil {
			if ip.To4() == nil {
				v6 = ip.String()
			} else {
				v4 = ip.String()
			}
		} else if addrs, err := net.LookupIP(clean); err == nil {
			for _, a := range addrs {
				if a.To4() != nil && v4 == "" {
					v4 = a.String()
				} else if a.To4() == nil && v6 == "" {
					v6 = a.String()
				}
			}
		}
	}
	_, _, det := s.ProbeNodeNetwork(v4, port, v6, port, "direct", "")
	var best *float64
	if det.IPv4Reachable && det.IPv4 != nil && det.IPv4.LatencyMs != nil {
		v := *det.IPv4.LatencyMs
		best = &v
	}
	if det.IPv6Reachable && det.IPv6 != nil && det.IPv6.LatencyMs != nil {
		v := *det.IPv6.LatencyMs
		if best == nil || v < *best {
			best = &v
		}
	}
	return det.IPv4Reachable || det.IPv6Reachable, best, det
}

func (s *Service) ProbeTLSHandshake(host string, port int, sni string) (bool, *float64, string) {
	clean := strings.Trim(strings.TrimSpace(host), "[]")
	if clean == "" || clean == "0.0.0.0" || port <= 0 || port > 65535 {
		return false, nil, "目标地址无效"
	}
	cfg := config.Get()
	dialHost, errMsg := resolveSafeDialHost(clean, cfg.EdgeAllowNonPublic)
	if errMsg != "" {
		return false, nil, "目标地址被安全策略跳过 (" + errMsg + ")"
	}
	cleanSNI := strings.Split(strings.TrimSpace(sni), ":")[0]
	if cleanSNI == "" {
		cleanSNI = "www.microsoft.com"
	}
	timeout := time.Duration(cfg.EdgeProbeTimeoutSec * float64(time.Second))
	if timeout < 3*time.Second {
		timeout = 3 * time.Second
	}
	t0 := time.Now()
	dialer := &net.Dialer{Timeout: timeout}
	conn, err := tls.DialWithDialer(dialer, "tcp", net.JoinHostPort(dialHost, strconv.Itoa(port)), &tls.Config{
		ServerName:         cleanSNI,
		InsecureSkipVerify: true, // REALITY fallback probe checks handshake reachability; target SNI verification uses VerifyRealitySNITarget
	})
	if err != nil {
		return false, nil, fmt.Sprintf("TLS/REALITY 握手失败 (%v)", err)
	}
	_ = conn.Close()
	lat := float64(time.Since(t0).Microseconds()) / 1000.0
	lat = float64(int(lat*10+0.5)) / 10.0
	return true, &lat, ""
}

func (s *Service) LogEvent(event string, fields map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if fields == nil {
		fields = map[string]any{}
	}
	fields["event"] = event
	fields["ts"] = time.Now().Format(time.RFC3339)
	line, err := json.Marshal(fields)
	if err != nil {
		return
	}
	f, err := os.OpenFile(s.auditPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = f.Write(append(line, '\n'))
	_ = f.Close()
	if fi, err := os.Stat(s.auditPath); err == nil && fi.Size() > 10*1024*1024 {
		_ = os.Rename(s.auditPath, s.auditPath+".1")
	}
}

func (s *Service) AuditLogPath() string {
	return s.auditPath
}

func (s *Service) ReadAuditLogs(limit int) []map[string]any {
	if limit <= 0 {
		limit = 100
	}
	f, err := os.Open(s.auditPath)
	if err != nil {
		return []map[string]any{}
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	start := len(lines) - limit
	if start < 0 {
		start = 0
	}
	out := make([]map[string]any, 0, len(lines)-start)
	for _, l := range lines[start:] {
		var m map[string]any
		if json.Unmarshal([]byte(l), &m) == nil {
			out = append(out, m)
		}
	}
	return out
}

func (s *Service) CleanAuditLog(keepLines int) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if keepLines < 0 {
		keepLines = 0
	}
	b, err := os.ReadFile(s.auditPath)
	if err != nil {
		return 0
	}
	raw := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(raw) == 1 && raw[0] == "" {
		return 0
	}
	if len(raw) <= keepLines {
		return 0
	}
	cleared := len(raw) - keepLines
	kept := strings.Join(raw[cleared:], "\n")
	if kept != "" {
		kept += "\n"
	}
	_ = os.WriteFile(s.auditPath, []byte(kept), 0o600)
	return cleared
}
