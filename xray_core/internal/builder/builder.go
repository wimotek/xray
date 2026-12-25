package builder

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type UserClient struct {
	ID    string `json:"id"`
	UUID  string `json:"uuid,omitempty"`
	Flow  string `json:"flow,omitempty"`
	Email string `json:"email"`
	Name  string `json:"name,omitempty"`
}

type BuildParams struct {
	CoreType      string
	NetMode       string
	Clients       []UserClient
	PrivateKey    string
	ShortID       string
	Port          int
	BridgePort    int
	StatsPort     int
	Dest          string
	ServerNames   []string
	ListenAddr    string
	IsStandalone  bool
	BlockCN        bool
	CNBlockApps    string
	CNBlockDomains string
	RuleSetDir     string
	Hy2Enabled    bool
	Hy2Port       int
	Hy2CertPath   string
	Hy2KeyPath    string
	Hy2Masquerade string
	Hy2UpMbps     int
	Hy2DownMbps   int
	LogLevel      string
}

func parseDestHostPort(dest, fallbackHost string) (string, int) {
	raw := strings.TrimSpace(dest)
	if raw == "" {
		raw = fallbackHost
	}
	if strings.Contains(raw, ":") && !strings.HasSuffix(raw, "]") {
		idx := strings.LastIndex(raw, ":")
		host := strings.Trim(raw[:idx], "[]")
		if p, err := strconv.Atoi(raw[idx+1:]); err == nil && p > 0 && p <= 65535 {
			if host == "" {
				host = fallbackHost
			}
			return host, p
		}
	}
	host := strings.Trim(raw, "[]")
	if host == "" {
		host = fallbackHost
	}
	return host, 443
}

var cnAppDomains = map[string][]string{
	"wechat":   {"weixin.qq.com", "wechat.com", "qlogo.cn", "wx.qq.com", "tenpay.com", "qpic.cn", "servicewechat.com", "wx.gtimg.com", "wx.qlogo.cn", "mmbiz.qpic.cn", "wechatapp.com", "wxs.qq.com"},
	"qq":       {"qq.com", "gtimg.cn", "gtimg.com", "qcloud.com", "im.qq.com", "qzone.com", "idqqimg.com", "qqmail.com"},
	"alipay":   {"alipay.com", "alipayobjects.com", "antgroup.com", "mybank.cn", "alipaydns.com", "alipaylog.com"},
	"taobao":   {"taobao.com", "tmall.com", "alicdn.com", "1688.com", "cainiao.com", "tbcache.com", "mmstat.com", "goofish.com"},
	"jd":       {"jd.com", "360buyimg.com", "jd.hk", "jdcloud.com", "jcloudcs.com"},
	"baidu":    {"baidu.com", "bdstatic.com", "baidupcs.com", "bdimg.com", "baidustatic.com"},
	"bilibili": {"bilibili.com", "hdslb.com", "bilivideo.com", "bilivideo.cn", "biliapi.net", "biliapi.com", "acgvideo.com"},
	"douyin":   {"douyin.com", "iesdouyin.com", "snssdk.com", "byteimg.com", "douyinvod.com", "toutiao.com", "pstatp.com", "bytedance.com", "douyinpic.com"},
	"netease":  {"163.com", "126.net", "126.com", "music.163.com", "music.126.net", "netease.com", "ydstatic.com"},
	"zhihu":    {"zhihu.com", "zhimg.com"},
	"bank":     {"unionpay.com", "95516.com", "icbc.com.cn", "ccb.com", "cmbchina.com", "abchina.com", "boc.cn", "bankcomm.com", "psbc.com", "cib.com.cn", "pingan.com"},
	"apple_cn": {"icloud.com.cn", "apple.com.cn", "aaplimg.com", "cdn-apple.com"},
}

func splitCSV(raw string) []string {
	var out []string
	cur := strings.NewReplacer(";", ",", "\n", ",", "\r", ",", "，", ",", " ", ",")
	for _, part := range strings.Split(cur.Replace(raw), ",") {
		p := strings.TrimSpace(part)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func cleanDomainSuffix(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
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
	if s == "" || !strings.Contains(s, ".") {
		return ""
	}
	if strings.ContainsAny(s, " \t\r\n*\"'<>\\") {
		return ""
	}
	return s
}

func resolveCNBlockDomains(appsCSV, customDomainsCSV string) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(d string) {
		c := cleanDomainSuffix(d)
		if c != "" && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	for _, appID := range splitCSV(appsCSV) {
		if list, ok := cnAppDomains[strings.ToLower(appID)]; ok {
			for _, d := range list {
				add(d)
			}
		}
	}
	for _, rawD := range splitCSV(customDomainsCSV) {
		add(rawD)
	}
	return out
}

func BuildConfig(p BuildParams) map[string]any {
	if p.CoreType == "singbox" {
		return buildSingboxConfig(p)
	}
	return buildXrayConfig(p)
}

func buildXrayConfig(p BuildParams) map[string]any {
	snis := p.ServerNames
	if len(snis) == 0 {
		snis = []string{"www.microsoft.com"}
	}
	dest := strings.TrimSpace(p.Dest)
	if dest == "" {
		dest = snis[0] + ":443"
	}
	logLevel := strings.ToLower(strings.TrimSpace(p.LogLevel))
	if logLevel == "" || logLevel == "warn" {
		logLevel = "warning"
	}
	listenAddr := strings.TrimSpace(p.ListenAddr)
	if listenAddr == "" {
		listenAddr = "0.0.0.0"
	}

	routingRules := []map[string]any{
		{
			"type":        "field",
			"ip":          []string{"geoip:private"},
			"outboundTag": "blocked",
		},
	}
	if p.BlockCN {
		routingRules = append(routingRules,
			map[string]any{"type": "field", "domain": []string{"geosite:cn"}, "outboundTag": "blocked"},
			map[string]any{"type": "field", "ip": []string{"geoip:cn"}, "outboundTag": "blocked"},
		)
	} else if blockDomains := resolveCNBlockDomains(p.CNBlockApps, p.CNBlockDomains); len(blockDomains) > 0 {
		xrayDomains := make([]string, 0, len(blockDomains))
		for _, d := range blockDomains {
			xrayDomains = append(xrayDomains, "domain:"+d)
		}
		routingRules = append(routingRules, map[string]any{
			"type":        "field",
			"domain":      xrayDomains,
			"outboundTag": "blocked",
		})
	}

	outbounds := []map[string]any{
		{"tag": "direct", "protocol": "freedom", "settings": map[string]any{}},
		{"tag": "blocked", "protocol": "blackhole", "settings": map[string]any{}},
	}

	inbounds := []map[string]any{}
	cfg := map[string]any{
		"log":       map[string]any{"loglevel": logLevel},
		"outbounds": outbounds,
		"routing": map[string]any{
			"domainStrategy": "IPIfNonMatch",
			"rules":          routingRules,
		},
	}

	if !p.IsStandalone {
		cfg["stats"] = map[string]any{}
		cfg["api"] = map[string]any{"tag": "api", "services": []string{"StatsService"}}
		cfg["policy"] = map[string]any{
			"levels": map[string]any{
				"0": map[string]any{
					"statsUserUplink":   true,
					"statsUserDownlink": true,
				},
			},
			"system": map[string]any{
				"statsInboundUplink":   true,
				"statsInboundDownlink": true,
			},
		}
		inbounds = append(inbounds, map[string]any{
			"tag":      "api",
			"listen":   "127.0.0.1",
			"port":     p.StatsPort,
			"protocol": "dokodemo-door",
			"settings": map[string]any{"address": "127.0.0.1"},
		})
		outbounds = append(outbounds, map[string]any{"tag": "api", "protocol": "freedom", "settings": map[string]any{}})
		cfg["outbounds"] = outbounds
		routingRules = append([]map[string]any{
			{"type": "field", "inboundTag": []string{"api"}, "outboundTag": "api"},
		}, routingRules...)
		cfg["routing"] = map[string]any{
			"domainStrategy": "IPIfNonMatch",
			"rules":          routingRules,
		}
	}

	if p.NetMode == "direct" {
		vlessClients := make([]map[string]any, 0, len(p.Clients))
		hy2Clients := make([]map[string]any, 0, len(p.Clients))
		for _, c := range p.Clients {
			uid := strings.TrimSpace(c.ID)
			if uid == "" {
				uid = strings.TrimSpace(c.UUID)
			}
			if uid == "" {
				continue
			}
			email := strings.TrimSpace(c.Email)
			if email == "" {
				email = strings.TrimSpace(c.Name)
			}
			if email == "" {
				email = uid
			}
			flow := strings.TrimSpace(c.Flow)
			if flow == "" {
				flow = "xtls-rprx-vision"
			}
			vlessClients = append(vlessClients, map[string]any{
				"id":    uid,
				"flow":  flow,
				"email": email,
			})
			hy2Clients = append(hy2Clients, map[string]any{
				"auth":  uid,
				"level": 0,
				"email": email,
			})
		}

		inbounds = append(inbounds, map[string]any{
			"tag":      "vless-direct",
			"listen":   listenAddr,
			"port":     p.Port,
			"protocol": "vless",
			"settings": map[string]any{
				"clients":    vlessClients,
				"decryption": "none",
			},
			"streamSettings": map[string]any{
				"network":  "tcp",
				"security": "reality",
				"realitySettings": map[string]any{
					"show":        false,
					"dest":        dest,
					"xver":        0,
					"serverNames": snis,
					"privateKey":  p.PrivateKey,
					"shortIds":    []string{p.ShortID},
				},
			},
			"sniffing": map[string]any{
				"enabled":      true,
				"destOverride": []string{"http", "tls", "quic"},
				"routeOnly":    true,
			},
		})

		if p.Hy2Enabled && p.Hy2Port > 0 && p.Hy2CertPath != "" && p.Hy2KeyPath != "" {
			hysteriaSettings := map[string]any{
				"version":        2,
				"udpIdleTimeout": 60,
			}
			masq := strings.TrimSpace(p.Hy2Masquerade)
			if strings.HasPrefix(masq, "http://") || strings.HasPrefix(masq, "https://") {
				hysteriaSettings["masquerade"] = map[string]any{
					"type":        "proxy",
					"url":         masq,
					"rewriteHost": true,
				}
			}
			streamSettings := map[string]any{
				"network":  "hysteria",
				"security": "tls",
				"tlsSettings": map[string]any{
					"alpn": []string{"h3"},
					"certificates": []map[string]any{
						{
							"certificateFile": p.Hy2CertPath,
							"keyFile":         p.Hy2KeyPath,
						},
					},
				},
				"hysteriaSettings": hysteriaSettings,
			}
			if p.Hy2UpMbps > 0 || p.Hy2DownMbps > 0 {
				qp := map[string]any{}
				if p.Hy2UpMbps > 0 {
					qp["up"] = strconv.Itoa(p.Hy2UpMbps) + " mbps"
				}
				if p.Hy2DownMbps > 0 {
					qp["down"] = strconv.Itoa(p.Hy2DownMbps) + " mbps"
				}
				streamSettings["finalmask"] = map[string]any{"quicParams": qp}
			}
			inbounds = append(inbounds, map[string]any{
				"tag":      "hysteria2-in",
				"listen":   listenAddr,
				"port":     p.Hy2Port,
				"protocol": "hysteria",
				"settings": map[string]any{
					"version": 2,
					"clients": hy2Clients,
				},
				"streamSettings": streamSettings,
				"sniffing": map[string]any{
					"enabled":      true,
					"destOverride": []string{"http", "tls", "quic"},
					"routeOnly":    true,
				},
			})
		}
	} else {
		bridgeClients := make([]map[string]any, 0, len(p.Clients))
		for _, c := range p.Clients {
			uid := strings.TrimSpace(c.ID)
			if uid == "" {
				uid = strings.TrimSpace(c.UUID)
			}
			if uid == "" {
				continue
			}
			email := strings.TrimSpace(c.Email)
			if email == "" {
				email = uid
			}
			bridgeClients = append(bridgeClients, map[string]any{
				"id":    uid,
				"email": email,
			})
		}
		inbounds = append(inbounds, map[string]any{
			"tag":      "vless-bridge",
			"listen":   "127.0.0.1",
			"port":     p.BridgePort,
			"protocol": "vless",
			"settings": map[string]any{
				"clients":    bridgeClients,
				"decryption": "none",
			},
			"streamSettings": map[string]any{
				"network":  "tcp",
				"security": "none",
			},
			"sniffing": map[string]any{
				"enabled":      true,
				"destOverride": []string{"http", "tls"},
				"routeOnly":    true,
			},
		})
	}

	cfg["inbounds"] = inbounds
	return cfg
}

func buildSingboxConfig(p BuildParams) map[string]any {
	snis := p.ServerNames
	if len(snis) == 0 {
		snis = []string{"www.microsoft.com"}
	}
	primarySNI := snis[0]
	destHost, destPort := parseDestHostPort(p.Dest, primarySNI)
	listenAddr := strings.TrimSpace(p.ListenAddr)
	if listenAddr == "" {
		listenAddr = "0.0.0.0"
	}
	logLevel := strings.ToLower(strings.TrimSpace(p.LogLevel))
	if logLevel == "" || logLevel == "warning" {
		logLevel = "warn"
	}

	vlessUsers := make([]map[string]any, 0, len(p.Clients))
	hy2Users := make([]map[string]any, 0, len(p.Clients))
	seen := make(map[string]bool)
	statUsers := make([]string, 0, len(p.Clients))

	for _, c := range p.Clients {
		uid := strings.TrimSpace(c.ID)
		if uid == "" {
			uid = strings.TrimSpace(c.UUID)
		}
		if uid == "" {
			continue
		}
		email := strings.TrimSpace(c.Email)
		if email == "" {
			email = strings.TrimSpace(c.Name)
		}
		if email == "" {
			email = uid
		}
		if !seen[email] {
			seen[email] = true
			statUsers = append(statUsers, email)
		}
		item := map[string]any{"name": email, "uuid": uid}
		if p.NetMode == "direct" {
			flow := strings.TrimSpace(c.Flow)
			if flow == "" {
				flow = "xtls-rprx-vision"
			}
			item["flow"] = flow
		}
		vlessUsers = append(vlessUsers, item)
		hy2Users = append(hy2Users, map[string]any{"name": email, "password": uid})
	}

	inbounds := []map[string]any{}
	if p.NetMode == "direct" {
		inbounds = append(inbounds, map[string]any{
			"type":        "vless",
			"tag":         "vless-direct",
			"listen":      listenAddr,
			"listen_port": p.Port,
			"users":       vlessUsers,
			"tls": map[string]any{
				"enabled":     true,
				"server_name": primarySNI,
				"reality": map[string]any{
					"enabled": true,
					"handshake": map[string]any{
						"server":      destHost,
						"server_port": destPort,
					},
					"private_key": p.PrivateKey,
					"short_id":    []string{p.ShortID},
				},
			},
		})
		if p.Hy2Enabled && p.Hy2Port > 0 && p.Hy2CertPath != "" && p.Hy2KeyPath != "" {
			hy2 := map[string]any{
				"type":        "hysteria2",
				"tag":         "hysteria2-in",
				"listen":      listenAddr,
				"listen_port": p.Hy2Port,
				"users":       hy2Users,
				"tls": map[string]any{
					"enabled":          true,
					"alpn":             []string{"h3"},
					"certificate_path": p.Hy2CertPath,
					"key_path":         p.Hy2KeyPath,
				},
			}
			if p.Hy2UpMbps > 0 {
				hy2["up_mbps"] = p.Hy2UpMbps
			}
			if p.Hy2DownMbps > 0 {
				hy2["down_mbps"] = p.Hy2DownMbps
			}
			if strings.TrimSpace(p.Hy2Masquerade) != "" {
				hy2["masquerade"] = strings.TrimSpace(p.Hy2Masquerade)
			}
			inbounds = append(inbounds, hy2)
		}
	} else {
		inbounds = append(inbounds, map[string]any{
			"type":        "vless",
			"tag":         "vless-bridge",
			"listen":      "127.0.0.1",
			"listen_port": p.BridgePort,
			"users":       vlessUsers,
		})
	}

	rules := []map[string]any{
		{"action": "sniff"},
		{"ip_is_private": true, "action": "reject"},
	}
	ruleSets := []map[string]any{}

	if p.BlockCN {
		geositePath := filepath.Join(p.RuleSetDir, "geosite-cn.srs")
		geoipPath := filepath.Join(p.RuleSetDir, "geoip-cn.srs")
		cnTags := []string{}
		hasGeosite := false
		if _, err := os.Stat(geositePath); err == nil {
			ruleSets = append(ruleSets, map[string]any{
				"type":   "local",
				"tag":    "geosite-cn",
				"format": "binary",
				"path":   geositePath,
			})
			cnTags = append(cnTags, "geosite-cn")
			hasGeosite = true
		}
		if _, err := os.Stat(geoipPath); err == nil {
			ruleSets = append(ruleSets, map[string]any{
				"type":   "local",
				"tag":    "geoip-cn",
				"format": "binary",
				"path":   geoipPath,
			})
			cnTags = append(cnTags, "geoip-cn")
		}
		if len(cnTags) > 0 {
			rules = append(rules, map[string]any{"rule_set": cnTags, "action": "reject"})
		}
		if !hasGeosite {
			rules = append(rules, map[string]any{"domain_suffix": []string{".cn"}, "action": "reject"})
		}
	} else if blockDomains := resolveCNBlockDomains(p.CNBlockApps, p.CNBlockDomains); len(blockDomains) > 0 {
		rules = append(rules, map[string]any{
			"domain_suffix": blockDomains,
			"action":        "reject",
		})
	}

	routeCfg := map[string]any{
		"rules": rules,
		"final": "direct",
	}
	if len(ruleSets) > 0 {
		routeCfg["rule_set"] = ruleSets
	}

	cfg := map[string]any{
		"log": map[string]any{
			"level":     logLevel,
			"timestamp": true,
		},
		"inbounds":  inbounds,
		"outbounds": []map[string]any{{"type": "direct", "tag": "direct"}},
		"route":     routeCfg,
	}

	if !p.IsStandalone {
		cfg["experimental"] = map[string]any{
			"v2ray_api": map[string]any{
				"listen": "127.0.0.1:" + strconv.Itoa(p.StatsPort),
				"stats": map[string]any{
					"enabled": true,
					"users":   statUsers,
				},
			},
		}
	}
	return cfg
}
