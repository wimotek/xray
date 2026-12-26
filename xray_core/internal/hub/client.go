package hub

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"wimotek/edge-agent/internal/builder"
	"wimotek/edge-agent/internal/health"
)

type Client struct {
	PanelURL       string
	NodeID         string
	NodeKeyFile    string
	NodeKey        string
	BootstrapToken string
	CoreType       string
	CertPinSHA256  string
	LastError      string
	httpClient     *http.Client
}

func NewClient(panelURL, nodeID, nodeKeyFile, bootstrapToken, coreType, certPinSHA256 string) *Client {
	c := &Client{
		PanelURL:       strings.TrimRight(strings.TrimSpace(panelURL), "/"),
		NodeID:         nodeID,
		NodeKeyFile:    nodeKeyFile,
		BootstrapToken: strings.TrimSpace(bootstrapToken),
		CoreType:       coreType,
		CertPinSHA256:  strings.ToLower(strings.ReplaceAll(strings.TrimSpace(certPinSHA256), ":", "")),
	}
	if raw, err := os.ReadFile(nodeKeyFile); err == nil {
		c.NodeKey = strings.TrimSpace(string(raw))
	}
	c.httpClient = buildHTTPClient(c.CertPinSHA256)
	return c
}

func buildHTTPClient(pinHex string) *http.Client {
	tlsCfg := &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true, // compatible with self-signed Hub panel certs; enforced via CertPinSHA256 when provided
	}
	if len(pinHex) == 64 {
		tlsCfg.VerifyPeerCertificate = func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return errors.New("hub presented no TLS certificate")
			}
			sum := sha256.Sum256(rawCerts[0])
			if hex.EncodeToString(sum[:]) != pinHex {
				return errors.New("hub TLS certificate pin mismatch")
			}
			return nil
		}
	}
	return &http.Client{
		Timeout: 12 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig:       tlsCfg,
			DialContext:           (&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout:   8 * time.Second,
			ResponseHeaderTimeout: 10 * time.Second,
			IdleConnTimeout:       90 * time.Second,
			MaxIdleConns:          8,
		},
	}
}

func (c *Client) SaveNodeKey(key string) {
	c.NodeKey = strings.TrimSpace(key)
	_ = os.MkdirAll(filepath.Dir(c.NodeKeyFile), 0o755)
	tmpFile := c.NodeKeyFile + ".tmp"
	if err := os.WriteFile(tmpFile, []byte(c.NodeKey+"\n"), 0o600); err == nil {
		if err := os.Rename(tmpFile, c.NodeKeyFile); err != nil {
			_ = os.Remove(tmpFile)
			_ = os.WriteFile(c.NodeKeyFile, []byte(c.NodeKey+"\n"), 0o600)
		}
	}
}

func (c *Client) PostJSON(endpoint string, payload any) (map[string]any, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		c.LastError = err.Error()
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		c.LastError = err.Error()
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "wimotek-edge-agent/1.0")
	if c.NodeKey != "" {
		req.Header.Set("X-Node-Token", c.NodeKey)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.LastError = err.Error()
		return nil, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		c.LastError = err.Error()
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(respBytes, &out); err != nil {
		c.LastError = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return map[string]any{"code": resp.StatusCode, "msg": string(respBytes)}, nil
	}
	if _, hasCode := out["code"]; !hasCode {
		out["code"] = resp.StatusCode
	}
	if resp.StatusCode >= 400 {
		c.LastError = fmt.Sprintf("HTTP %d", resp.StatusCode)
	} else {
		c.LastError = ""
	}
	return out, nil
}

func IsPendingApproval(resp map[string]any) bool {
	if resp == nil {
		return false
	}
	if b, ok := resp["pending_approval"].(bool); ok && b {
		return true
	}
	if v, ok := resp["is_approved"]; ok && fmt.Sprint(v) == "0" {
		return true
	}
	msg := fmt.Sprint(resp["msg"])
	for _, kw := range []string{"隔离拦截", "待审隔离", "待审批", "尚未获得管理员批准"} {
		if strings.Contains(msg, kw) {
			return true
		}
	}
	return false
}

type HeartbeatParams struct {
	NetMode       string
	PreferredMode string
	IP            string
	IPv4          string
	IPv6          string
	Port          int
	Dest          string
	SNI           string
	ServerNames   string
	PBK           string
	SID           string
	BlockCN        bool
	CNBlockApps    string
	CNBlockDomains string
	Hy2Enabled     bool
	Hy2Port       int
	Hy2SNI        string
	Hy2Mport      string
	Hy2Insecure   bool
	Hy2CertSHA256 string
	Health        health.Status
}

func (c *Client) SendHeartbeat(p HeartbeatParams) (map[string]any, bool) {
	if c.PanelURL == "" {
		return nil, false
	}
	var v4, v6 any
	var v4p, v6p any
	if p.IPv4 != "" {
		v4 = p.IPv4
		v4p = p.Port
	}
	if p.IPv6 != "" {
		v6 = p.IPv6
		v6p = p.Port
	}
	mode := "auto"
	if p.PreferredMode == "direct" || p.PreferredMode == "reverse_wss" {
		mode = p.PreferredMode
	}
	hy2En := 0
	hy2Port := 0
	hy2SNI := ""
	hy2Mport := ""
	if p.Hy2Enabled {
		hy2En = 1
		hy2Port = p.Hy2Port
		hy2SNI = p.Hy2SNI
		hy2Mport = p.Hy2Mport
	}
	hy2Ins := 0
	if p.Hy2Insecure {
		hy2Ins = 1
	}
	blockCN := 0
	if p.BlockCN {
		blockCN = 1
	}
	payload := map[string]any{
		"node_id":                c.NodeID,
		"node_uuid":              c.NodeID,
		"core_type":              c.CoreType,
		"ip":                     p.IP,
		"port":                   p.Port,
		"public_ipv4":            v4,
		"public_ipv4_port":       v4p,
		"public_ipv6":            v6,
		"public_ipv6_port":       v6p,
		"dest":                   p.Dest,
		"sni":                    p.SNI,
		"server_names":           p.ServerNames,
		"pbk":                    p.PBK,
		"sid":                    p.SID,
		"public_key_fingerprint": p.PBK,
		"net_mode":               mode,
		"active_net_mode":        p.NetMode,
		"hy2_enabled":            hy2En,
		"hy2_port":               hy2Port,
		"hy2_sni":                hy2SNI,
		"hy2_mport":              hy2Mport,
		"hy2_insecure":           hy2Ins,
		"hy2_cert_sha256":        strings.ToLower(strings.TrimSpace(p.Hy2CertSHA256)),
		"block_cn":               blockCN,
		"cn_block_apps":          strings.TrimSpace(p.CNBlockApps),
		"cn_block_domains":       strings.TrimSpace(p.CNBlockDomains),
		"health":                 p.Health,
	}
	isBoot := c.NodeKey == ""
	if isBoot {
		payload["bootstrap_token"] = c.BootstrapToken
	} else {
		payload["node_key"] = c.NodeKey
	}

	endpoint := c.PanelURL + "/api/node/heartbeat"
	resp, err := c.PostJSON(endpoint, payload)
	if err != nil || resp == nil {
		return nil, false
	}
	if intFromAny(resp["code"], 200) == 403 && !isBoot && c.BootstrapToken != "" {
		delete(payload, "node_key")
		payload["bootstrap_token"] = c.BootstrapToken
		if retryResp, rerr := c.PostJSON(endpoint, payload); rerr == nil && retryResp != nil {
			resp = retryResp
		}
	}
	if assigned, ok := resp["tofu_assigned_key"].(string); ok && strings.TrimSpace(assigned) != "" {
		c.SaveNodeKey(assigned)
		masked := assigned
		if len(assigned) > 10 {
			masked = assigned[:6] + "..." + assigned[len(assigned)-4:]
		}
		if IsPendingApproval(resp) {
			fmt.Printf("[HubSync] ⏳ TOFU 首次建档完成，节点已进入【待审批隔离区】(%s)，等待管理员审批...\n", masked)
		} else {
			fmt.Printf("[HubSync] 🎉 TOFU 信任协商成功并已准入上线！(%s)\n", masked)
		}
	}
	if rotated, ok := resp["new_node_key"].(string); ok && strings.TrimSpace(rotated) != "" {
		c.SaveNodeKey(rotated)
		fmt.Println("[HubSync] 🔄 主控下发轮换密钥，新密钥已固化存盘。")
	}
	return resp, true
}

type SyncResponse struct {
	Code       int                  `json:"code"`
	NodeConfig map[string]any       `json:"node_config"`
	Users      []builder.UserClient `json:"users"`
}

func (c *Client) FetchSync() *SyncResponse {
	if c.PanelURL == "" || c.NodeKey == "" {
		return nil
	}
	endpoint := fmt.Sprintf("%s/api/node/sync?node_id=%s", c.PanelURL, url.QueryEscape(c.NodeID))
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "wimotek-edge-agent/1.0")
	req.Header.Set("X-Node-Token", c.NodeKey)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	if err != nil {
		return nil
	}
	var out SyncResponse
	if err := json.Unmarshal(body, &out); err != nil || out.Code != 200 {
		return nil
	}
	return &out
}

func (c *Client) ReportTraffic(agg map[string]int64) {
	if c.PanelURL == "" || c.NodeKey == "" || len(agg) == 0 {
		return
	}
	items := make([]map[string]any, 0, len(agg))
	for email, bytesVal := range agg {
		if bytesVal > 0 {
			items = append(items, map[string]any{"email": email, "bytes": bytesVal})
		}
	}
	if len(items) == 0 {
		return
	}
	_, err := c.PostJSON(c.PanelURL+"/api/node/traffic", map[string]any{
		"node_id": c.NodeID,
		"token":   c.NodeKey,
		"traffic": items,
	})
	if err == nil {
		fmt.Printf("[Traffic] 📊 成功回传结算 %d 位用户双协议增量流量\n", len(items))
	}
}

func intFromAny(v any, def int) int {
	switch t := v.(type) {
	case float64:
		return int(t)
	case int:
		return t
	case json.Number:
		if n, err := t.Int64(); err == nil {
			return int(n)
		}
	}
	return def
}
