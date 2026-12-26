package server

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"wimotek/hub-go/internal/common"
	"wimotek/hub-go/internal/db"
	"wimotek/hub-go/internal/models"
	"wimotek/hub-go/internal/security"
)

const (
	mcpServerName            = "wimotek-hub-mcp"
	mcpServerVersion         = "2.0.0-go"
	mcpDefaultProtocolVer    = "2025-03-26"
)

var mcpSupportedProtocols = map[string]bool{
	"2024-11-05": true,
	"2025-03-26": true,
	"2025-06-18": true,
}

type mcpConfig struct {
	enabled          bool
	mode             string
	allowDestructive bool
	token            string
	lastUsedAt       string
}

type mcpToolDef struct {
	name        string
	scope       string // read | write | destructive
	summary     string
	description string
	inputSchema map[string]any
	readOnly    bool
	destructive bool
	handler     func(args map[string]any) (any, error)
}

func loadMCPConfig() mcpConfig {
	vals := db.Get().GetSettingsBatch(map[string]string{
		"mcp_enabled":           "false",
		"mcp_mode":              "readonly",
		"mcp_allow_destructive": "false",
		"mcp_token":             "",
		"mcp_last_used_at":      "",
	})
	mode := strings.ToLower(strings.TrimSpace(vals["mcp_mode"]))
	if mode != "readonly" && mode != "readwrite" {
		mode = "readonly"
	}
	return mcpConfig{
		enabled:          strings.EqualFold(vals["mcp_enabled"], "true"),
		mode:             mode,
		allowDestructive: mode == "readwrite" && strings.EqualFold(vals["mcp_allow_destructive"], "true"),
		token:            strings.TrimSpace(vals["mcp_token"]),
		lastUsedAt:       strings.TrimSpace(vals["mcp_last_used_at"]),
	}
}

func mcpMaskToken(tok string) string {
	if tok == "" {
		return ""
	}
	if len(tok) <= 10 {
		return "******"
	}
	return tok[:6] + "..." + tok[len(tok)-4:]
}

func mcpScopeAllowed(scope string, cfg mcpConfig) bool {
	switch scope {
	case "read":
		return true
	case "write":
		return cfg.mode == "readwrite"
	case "destructive":
		return cfg.mode == "readwrite" && cfg.allowDestructive
	default:
		return false
	}
}

func mcpJSONRPCResult(id, result any) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "result": result}
}

func mcpJSONRPCError(id any, code int, msg string) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": msg}}
}

func mcpTools() []mcpToolDef {
	return []mcpToolDef{
		{
			name:        "get_system_overview",
			scope:       "read",
			summary:     "获取集群节点与用户概览统计",
			description: "返回节点总数、在线/待审节点数、用户总数与活跃用户数。",
			inputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
			readOnly:    true,
			handler: func(_ map[string]any) (any, error) {
				nowTS := float64(time.Now().UnixNano()) / 1e9
				nodes := db.Get().ListAllNodes()
				online, pending := 0, 0
				for _, n := range nodes {
					if n.IsApproved == 0 {
						pending++
					}
					if ok, _, _ := common.EvaluateNodeSubHealth(n, nowTS); ok {
						online++
					}
				}
				var totalUsers, activeUsers int
				d := db.Get().DB()
				_ = d.QueryRow("SELECT COUNT(*) FROM users").Scan(&totalUsers)
				_ = d.QueryRow("SELECT COUNT(*) FROM users WHERE status = 1 AND is_verified = 1").Scan(&activeUsers)
				return map[string]any{
					"nodes_total":   len(nodes),
					"nodes_online":  online,
					"nodes_pending": pending,
					"users_total":   totalUsers,
					"users_active":  activeUsers,
				}, nil
			},
		},
		{
			name:        "list_nodes",
			scope:       "read",
			summary:     "列出全部节点及健康状态",
			description: "返回集群所有节点的基础信息、核心类型、Hy2 配置与订阅健康状态。",
			inputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
			readOnly:    true,
			handler: func(_ map[string]any) (any, error) {
				nowTS := float64(time.Now().UnixNano()) / 1e9
				nodes := db.Get().ListAllNodes()
				out := make([]map[string]any, 0, len(nodes))
				for _, n := range nodes {
					m := common.EnrichNodeMap(n, nowTS)
					delete(m, "node_key")
					out = append(out, m)
				}
				return map[string]any{"nodes": out}, nil
			},
		},
		{
			name:        "list_users",
			scope:       "read",
			summary:     "分页查询用户列表",
			description: "查询用户账号、流量配额、已用流量与到期时间（不含密码哈希）。",
			inputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"limit": map[string]any{"type": "integer", "description": "最大返回条数 (1~200)", "default": 50},
				},
			},
			readOnly: true,
			handler: func(args map[string]any) (any, error) {
				lim := intField(args, "limit", 50)
				if lim < 1 {
					lim = 1
				} else if lim > 200 {
					lim = 200
				}
				rows, err := db.Get().DB().Query("SELECT "+db.UserSelectCols+" FROM users ORDER BY id ASC LIMIT ?", lim)
				if err != nil {
					return nil, err
				}
				defer rows.Close()
				out := []models.User{}
				for rows.Next() {
					if u, err := db.ScanUser(rows); err == nil {
						out = append(out, u)
					}
				}
				return map[string]any{"users": out}, nil
			},
		},
		{
			name:        "get_audit_logs",
			scope:       "read",
			summary:     "查看最近安全审计日志",
			description: "返回 Hub 最近记录的审计事件。",
			inputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"limit": map[string]any{"type": "integer", "default": 50},
				},
			},
			readOnly: true,
			handler: func(args map[string]any) (any, error) {
				lim := intField(args, "limit", 50)
				if lim < 1 || lim > 300 {
					lim = 50
				}
				return map[string]any{"logs": listAuditLogs(lim)}, nil
			},
		},
		{
			name:        "edit_user_quota",
			scope:       "write",
			summary:     "修改用户流量配额、到期时间或用户组",
			description: "更新指定用户的流量上限 (MB)、到期时间与所属分组。",
			inputSchema: map[string]any{
				"type":     "object",
				"required": []string{"username"},
				"properties": map[string]any{
					"username":    map[string]any{"type": "string"},
					"limit_mb":    map[string]any{"type": "integer"},
					"expire_date": map[string]any{"type": "string"},
					"user_group":  map[string]any{"type": "string"},
				},
			},
			handler: func(args map[string]any) (any, error) {
				uname := strField(args, "username")
				if uname == "" {
					return nil, fmt.Errorf("缺少 username")
				}
				d := db.Get().DB()
				if d == nil {
					return nil, fmt.Errorf("数据库未就绪")
				}
				u, err := db.ScanUser(d.QueryRow("SELECT "+db.UserSelectCols+" FROM users WHERE username = ? LIMIT 1", uname))
				if err != nil {
					return nil, fmt.Errorf("用户不存在: %s", uname)
				}
				limitMB := u.TrafficLimitMB
				if _, ok := args["limit_mb"]; ok {
					limitMB = int64(intField(args, "limit_mb", int(limitMB)))
					if limitMB < 0 || limitMB > 104857600 {
						return nil, fmt.Errorf("limit_mb 必须在 0 ~ 104857600 之间")
					}
				}
				exp := u.ExpireDate
				if raw := strField(args, "expire_date"); raw != "" {
					exp = common.NormalizeExpireDate(raw)
				}
				grp := orDef(strField(args, "user_group"), u.UserGroup)
				_, err = d.Exec("UPDATE users SET traffic_limit_mb=?, expire_date=?, user_group=? WHERE id=?", limitMB, exp, grp, u.ID)
				if err != nil {
					return nil, err
				}
				db.Get().InvalidateUsersCache()
				return map[string]any{"ok": true, "username": uname, "limit_mb": limitMB, "expire_date": exp, "user_group": grp}, nil
			},
		},
		{
			name:        "update_node_config",
			scope:       "write",
			summary:     "修改节点名称、SNI、Hy2 或回国管控策略",
			description: "更新节点配置并刷新节点缓存。block_cn 默认为 false（允许回国），可全局禁回国或通过 cn_block_apps/cn_block_domains 精细禁用。",
			inputSchema: map[string]any{
				"type":     "object",
				"required": []string{"node_id"},
				"properties": map[string]any{
					"node_id":          map[string]any{"type": "string"},
					"name":             map[string]any{"type": "string"},
					"hy2_enabled":      map[string]any{"type": "boolean"},
					"hy2_port":         map[string]any{"type": "integer"},
					"hy2_sni":          map[string]any{"type": "string"},
					"hy2_insecure":     map[string]any{"type": "boolean"},
					"hy2_mport":        map[string]any{"type": "string"},
					"block_cn":         map[string]any{"type": "boolean"},
					"cn_block_apps":    map[string]any{"type": "string"},
					"cn_block_domains": map[string]any{"type": "string"},
					"status":           map[string]any{"type": "integer"},
				},
			},
			handler: func(args map[string]any) (any, error) {
				nid := strField(args, "node_id")
				if nid == "" {
					return nil, fmt.Errorf("缺少 node_id")
				}
				d := db.Get().DB()
				n, err := db.ScanNode(d.QueryRow("SELECT "+db.NodeSelectCols+" FROM nodes WHERE node_id = ? LIMIT 1", nid))
				if err != nil {
					return nil, fmt.Errorf("节点不存在: %s", nid)
				}
				name := orDef(strField(args, "name"), n.Name)
				hy2En := n.Hy2Enabled
				if _, ok := args["hy2_enabled"]; ok {
					if boolField(args, "hy2_enabled", false) {
						hy2En = 1
					} else {
						hy2En = 0
					}
				}
				hy2Port := n.Hy2Port
				if rawP := strField(args, "hy2_port"); rawP != "" {
					pVal := intField(args, "hy2_port", hy2Port)
					if pVal >= 0 && pVal <= 65535 {
						hy2Port = pVal
					}
				}
				hy2SNI := n.Hy2SNI
				if _, ok := args["hy2_sni"]; ok {
					sni := strField(args, "hy2_sni")
					if len(sni) > 255 {
						sni = sni[:255]
					}
					hy2SNI = sni
				}
				hy2Insecure := n.Hy2Insecure
				if _, ok := args["hy2_insecure"]; ok {
					if boolField(args, "hy2_insecure", true) {
						hy2Insecure = 1
					} else {
						hy2Insecure = 0
					}
				}
				hy2Mport := n.Hy2Mport
				if _, ok := args["hy2_mport"]; ok {
					raw := strField(args, "hy2_mport")
					if raw == "" {
						hy2Mport = ""
					} else {
						norm := common.NormalizeHy2Mport(raw)
						if norm == "" {
							return nil, fmt.Errorf("hy2_mport 格式无效")
						}
						hy2Mport = norm
					}
				}
				hy2SNI = strings.TrimSpace(hy2SNI)
				if hy2En == 1 {
					if hy2Port <= 0 {
						hy2Port = n.Port
						if hy2Port <= 0 {
							hy2Port = 443
						}
					}
				}
				blockCN := n.BlockCN
				if _, ok := args["block_cn"]; ok {
					if boolField(args, "block_cn", false) {
						blockCN = 1
					} else {
						blockCN = 0
					}
				}
				cnBlockApps := n.CNBlockApps
				if _, ok := args["cn_block_apps"]; ok {
					cnBlockApps = common.NormalizeCNBlockApps(strField(args, "cn_block_apps"))
				}
				cnBlockDomains := n.CNBlockDomains
				if _, ok := args["cn_block_domains"]; ok {
					cnBlockDomains = common.NormalizeCNBlockDomains(strField(args, "cn_block_domains"))
				}
				status := intField(args, "status", n.Status)
				agentHealthOut := n.AgentHealth
				hy2Changed := hy2En != n.Hy2Enabled || hy2Port != n.Hy2Port || hy2SNI != n.Hy2SNI || hy2Insecure != n.Hy2Insecure || hy2Mport != n.Hy2Mport
				if hy2Changed && strings.TrimSpace(agentHealthOut) != "" {
					if ah := common.ParseAgentHealth(agentHealthOut); ah != nil {
						delete(ah, "hy2_ready")
						if b, merr := json.Marshal(ah); merr == nil {
							agentHealthOut = string(b)
						}
					}
				}
				_, err = d.Exec("UPDATE nodes SET name=?, hy2_enabled=?, hy2_port=?, hy2_sni=?, hy2_insecure=?, hy2_mport=?, block_cn=?, cn_block_apps=?, cn_block_domains=?, status=?, agent_health=? WHERE node_id=?",
					name, hy2En, hy2Port, hy2SNI, hy2Insecure, hy2Mport, blockCN, cnBlockApps, cnBlockDomains, status, agentHealthOut, nid)
				if err != nil {
					return nil, err
				}
				db.Get().InvalidateNodesCache()
				effectiveHy2SNI := hy2SNI
				if effectiveHy2SNI == "" {
					if snis := common.GetNodeSNIs(n); len(snis) > 0 {
						effectiveHy2SNI = snis[0]
					}
				}
				return map[string]any{
					"ok":                true,
					"node_id":           nid,
					"name":              name,
					"hy2_enabled":       hy2En,
					"hy2_port":          hy2Port,
					"hy2_sni":           hy2SNI,
					"effective_hy2_sni": effectiveHy2SNI,
					"hy2_insecure":      hy2Insecure,
					"hy2_mport":         hy2Mport,
					"block_cn":          blockCN,
					"cn_block_apps":    cnBlockApps,
					"cn_block_domains": cnBlockDomains,
					"status":           status,
				}, nil
			},
		},
		{
			name:        "generate_cards",
			scope:       "write",
			summary:     "批量生成充值卡密",
			description: "按指定数量、流量与天数生成卡密。",
			inputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"count":      map[string]any{"type": "integer", "default": 1},
					"traffic_gb": map[string]any{"type": "integer", "default": 50},
					"days":       map[string]any{"type": "integer", "default": 30},
					"is_monthly": map[string]any{"type": "boolean", "default": false},
				},
			},
			handler: func(args map[string]any) (any, error) {
				cnt := intField(args, "count", 1)
				if cnt < 1 || cnt > 100 {
					return nil, fmt.Errorf("count 必须在 1~100 之间")
				}
				gb := intField(args, "traffic_gb", 50)
				days := intField(args, "days", 30)
				isMonthly := 0
				if boolField(args, "is_monthly", false) {
					isMonthly = 1
				}
				nowStr := time.Now().Format("2006-01-02 15:04:05")
				d := db.Get().DB()
				codes := make([]string, 0, cnt)
				for i := 0; i < cnt; i++ {
					code := "XM-" + strings.ToUpper(db.RandHex(6))
					if _, err := d.Exec("INSERT INTO cards (code, traffic_gb, days, is_used, created_at, is_monthly) VALUES (?, ?, ?, 0, ?, ?)",
						code, gb, days, nowStr, isMonthly); err == nil {
						codes = append(codes, code)
					}
				}
				return map[string]any{"ok": true, "codes": codes, "count": len(codes)}, nil
			},
		},
		{
			name:        "delete_node",
			scope:       "destructive",
			summary:     "永久吊销并删除节点（高危）",
			description: "从集群数据库中永久删除指定节点。",
			destructive: true,
			inputSchema: map[string]any{
				"type":       "object",
				"required":   []string{"node_id"},
				"properties": map[string]any{"node_id": map[string]any{"type": "string"}},
			},
			handler: func(args map[string]any) (any, error) {
				nid := strField(args, "node_id")
				if nid == "" {
					return nil, fmt.Errorf("缺少 node_id")
				}
				_, err := db.Get().DB().Exec("DELETE FROM nodes WHERE node_id = ?", nid)
				if err != nil {
					return nil, err
				}
				db.Get().InvalidateNodesCache()
				return map[string]any{"ok": true, "deleted_node_id": nid}, nil
			},
		},
		{
			name:        "delete_user",
			scope:       "destructive",
			summary:     "永久删除用户账号（高危）",
			description: "从数据库中永久删除指定用户。",
			destructive: true,
			inputSchema: map[string]any{
				"type":       "object",
				"required":   []string{"username"},
				"properties": map[string]any{"username": map[string]any{"type": "string"}},
			},
			handler: func(args map[string]any) (any, error) {
				uname := strField(args, "username")
				if uname == "" {
					return nil, fmt.Errorf("缺少 username")
				}
				d := db.Get().DB()
				if d == nil {
					return nil, fmt.Errorf("数据库未就绪")
				}
				var role string
				if err := d.QueryRow("SELECT COALESCE(role,'user') FROM users WHERE username = ? LIMIT 1", uname).Scan(&role); err != nil {
					return nil, fmt.Errorf("用户不存在: %s", uname)
				}
				if strings.EqualFold(role, "admin") {
					return nil, fmt.Errorf("安全策略禁止通过 MCP 删除管理员账号: %s", uname)
				}
				_, err := d.Exec("DELETE FROM users WHERE username = ? AND role != 'admin'", uname)
				if err != nil {
					return nil, err
				}
				db.Get().InvalidateUsersCache()
				return map[string]any{"ok": true, "deleted_username": uname}, nil
			},
		},
	}
}

func buildAdminMCPPayload(r *http.Request, cfg mcpConfig, plainToken string) map[string]any {
	_, _, baseURL := common.ResolvePublicEndpoint(r)
	tools := mcpTools()
	catalog := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		catalog = append(catalog, map[string]any{
			"name":    t.name,
			"scope":   t.scope,
			"summary": t.summary,
			"enabled": mcpScopeAllowed(t.scope, cfg),
		})
	}
	lastUsed := orDef(cfg.lastUsedAt, "尚未调用")
	payload := map[string]any{
		"mcp_enabled":           cfg.enabled,
		"mcp_mode":              cfg.mode,
		"mcp_allow_destructive": cfg.allowDestructive,
		"has_token":             cfg.token != "",
		"token_masked":          mcpMaskToken(cfg.token),
		"mcp_endpoint_url":      strings.TrimRight(baseURL, "/") + "/api/mcp",
		"mcp_last_used_at":      lastUsed,
		"protocol_version":      mcpDefaultProtocolVer,
		"tool_catalog":          catalog,
	}
	if plainToken != "" {
		payload["generated_token"] = plainToken
	}
	return payload
}

func dispatchMCPMessage(msg map[string]any, cfg mcpConfig, ip string) map[string]any {
	_, hasID := msg["id"]
	reqID := msg["id"]
	ver, _ := msg["jsonrpc"].(string)
	method := strField(msg, "method")
	if ver != "2.0" || method == "" {
		return mcpJSONRPCError(reqID, -32600, "Invalid JSON-RPC 2.0 Request")
	}
	params := map[string]any{}
	if rawP, ok := msg["params"]; ok && rawP != nil {
		pMap, ok := rawP.(map[string]any)
		if !ok {
			return mcpJSONRPCError(reqID, -32602, "params 必须为 JSON 对象")
		}
		params = pMap
	}
	if strings.HasPrefix(method, "notifications/") {
		return nil
	}
	if !hasID && (method == "initialized" || method == "cancelled") {
		return nil
	}

	switch method {
	case "initialize":
		reqVer := strField(params, "protocolVersion")
		negVer := mcpDefaultProtocolVer
		if mcpSupportedProtocols[reqVer] {
			negVer = reqVer
		}
		modeDesc := "只读巡检模式（仅允许查询与测活）"
		if cfg.mode == "readwrite" {
			if cfg.allowDestructive {
				modeDesc = "读写运维模式（已开启高危删除权限）"
			} else {
				modeDesc = "读写运维模式（禁止永久删除节点与用户）"
			}
		}
		return mcpJSONRPCResult(reqID, map[string]any{
			"protocolVersion": negVer,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": mcpServerName, "version": mcpServerVersion},
			"instructions":    fmt.Sprintf("Xray/Sing-box REALITY 集群运维 MCP 服务。当前权限模式：%s。", modeDesc),
		})
	case "ping":
		return mcpJSONRPCResult(reqID, map[string]any{})
	case "resources/list":
		return mcpJSONRPCResult(reqID, map[string]any{"resources": []any{}})
	case "prompts/list":
		return mcpJSONRPCResult(reqID, map[string]any{"prompts": []any{}})
	case "tools/list":
		allowed := []map[string]any{}
		for _, t := range mcpTools() {
			if mcpScopeAllowed(t.scope, cfg) {
				allowed = append(allowed, map[string]any{
					"name":        t.name,
					"description": t.description,
					"inputSchema": t.inputSchema,
					"annotations": map[string]any{
						"readOnlyHint":    t.readOnly,
						"destructiveHint": t.destructive,
					},
				})
			}
		}
		return mcpJSONRPCResult(reqID, map[string]any{"tools": allowed})
	case "tools/call":
		toolName := strField(params, "name")
		toolArgs := map[string]any{}
		if rawA, ok := params["arguments"]; ok && rawA != nil {
			aMap, ok := rawA.(map[string]any)
			if !ok {
				return mcpJSONRPCError(reqID, -32602, "tools/call 的 arguments 必须为 JSON 对象")
			}
			toolArgs = aMap
		}
		var found *mcpToolDef
		for _, t := range mcpTools() {
			if t.name == toolName {
				tc := t
				found = &tc
				break
			}
		}
		if found == nil {
			return mcpJSONRPCError(reqID, -32602, "未知工具: "+toolName)
		}
		if !mcpScopeAllowed(found.scope, cfg) {
			db.Get().AddAuditLog("warn", "MCP_TOOL_DENIED", strField(toolArgs, "node_id"), "", ip,
				fmt.Sprintf("拒绝 MCP 工具 [%s] (scope=%s), mode=%s destructive=%v", toolName, found.scope, cfg.mode, cfg.allowDestructive))
			return mcpJSONRPCError(reqID, -32003, fmt.Sprintf("当前 MCP 权限模式 (%s) 不允许执行工具 [%s]", cfg.mode, toolName))
		}
		db.Get().SetSetting("mcp_last_used_at", time.Now().Format("2006-01-02 15:04:05"))
		payload, err := found.handler(toolArgs)
		if err != nil {
			db.Get().AddAuditLog("warn", "MCP_TOOL_ERROR", strField(toolArgs, "node_id"), "", ip, fmt.Sprintf("MCP 调用 [%s] 失败: %v", toolName, err))
			b, _ := json.Marshal(map[string]any{"ok": false, "error": err.Error()})
			return mcpJSONRPCResult(reqID, map[string]any{
				"content": []map[string]any{{"type": "text", "text": string(b)}},
				"isError": true,
			})
		}
		db.Get().AddAuditLog("info", "MCP_TOOL_CALL", strField(toolArgs, "node_id"), "", ip, fmt.Sprintf("MCP 调用 [%s] 成功 (mode=%s)", toolName, cfg.mode))
		b, _ := json.MarshalIndent(payload, "", "  ")
		return mcpJSONRPCResult(reqID, map[string]any{
			"content": []map[string]any{{"type": "text", "text": string(b)}},
			"isError": false,
		})
	default:
		return mcpJSONRPCError(reqID, -32601, "Method not found: "+method)
	}
}

func (s *Server) handleMCPEndpoint(w http.ResponseWriter, r *http.Request) {
	cfg := loadMCPConfig()
	if !cfg.enabled {
		writeJSON(w, http.StatusForbidden, mcpJSONRPCError(nil, -32001, "MCP 服务当前未启用，请在管理员设置中开启"))
		return
	}
	if cfg.token == "" {
		w.Header().Set("WWW-Authenticate", `Bearer realm="xray-hub-mcp"`)
		writeJSON(w, http.StatusUnauthorized, mcpJSONRPCError(nil, -32001, "MCP 访问令牌尚未生成，请在后台先生成令牌"))
		return
	}
	authHdr := strings.TrimSpace(r.Header.Get("Authorization"))
	provided := ""
	if strings.HasPrefix(strings.ToLower(authHdr), "bearer ") {
		provided = strings.TrimSpace(authHdr[7:])
	}
	ip := security.GetClientIP(r)
	if provided == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(cfg.token)) != 1 {
		if ok, _, _ := security.ConsumeRateLimit("mcp_auth_fail", ip, 15, 300, true); !ok {
			writeRateLimit(w, "MCP 令牌鉴权失败次数过多，IP 已临时限流", 300, 0, 0)
			return
		}
		w.Header().Set("WWW-Authenticate", `Bearer realm="xray-hub-mcp"`)
		writeJSON(w, http.StatusUnauthorized, mcpJSONRPCError(nil, -32001, "无效或缺失的 Authorization Bearer 令牌"))
		return
	}
	security.ResetRateCounter("mcp_auth_fail", ip, true)

	if r.Method == http.MethodGet {
		w.Header().Set("Allow", "POST, DELETE")
		writeJSON(w, http.StatusMethodNotAllowed, mcpJSONRPCError(nil, -32000, "当前 MCP 端点为无状态 Streamable HTTP，仅支持 POST JSON-RPC 请求"))
		return
	}
	if r.Method == http.MethodDelete {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "msg": "MCP session closed"})
		return
	}

	rawBytes, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, mcpJSONRPCError(nil, -32700, "Parse error: 无法读取请求体"))
		return
	}
	var parsed any
	if err := json.Unmarshal(rawBytes, &parsed); err != nil {
		writeJSON(w, http.StatusBadRequest, mcpJSONRPCError(nil, -32700, "Parse error: 请求体必须为合法 JSON"))
		return
	}

	if arr, ok := parsed.([]any); ok {
		if len(arr) == 0 || len(arr) > 20 {
			writeJSON(w, http.StatusBadRequest, mcpJSONRPCError(nil, -32600, "Invalid Request: 批处理数组长度必须在 1~20 之间"))
			return
		}
		resps := make([]map[string]any, 0, len(arr))
		for _, item := range arr {
			m, ok := item.(map[string]any)
			if !ok {
				resps = append(resps, mcpJSONRPCError(nil, -32600, "Invalid Request"))
				continue
			}
			if res := dispatchMCPMessage(m, cfg, ip); res != nil {
				resps = append(resps, res)
			}
		}
		if len(resps) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		writeJSON(w, http.StatusOK, resps)
		return
	}

	msg, ok := parsed.(map[string]any)
	if !ok {
		writeJSON(w, http.StatusBadRequest, mcpJSONRPCError(nil, -32600, "Invalid Request"))
		return
	}
	res := dispatchMCPMessage(msg, cfg, ip)
	if res == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleAdminMCPConfig(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "data": buildAdminMCPPayload(r, loadMCPConfig(), "")})
}

func (s *Server) handleAdminMCPSave(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	enabled := boolField(data, "mcp_enabled", false)
	mode := strings.ToLower(orDef(strField(data, "mcp_mode"), "readonly"))
	if mode != "readonly" && mode != "readwrite" {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "不支持的权限模式，仅支持 readonly 或 readwrite"})
		return
	}
	allowDest := mode == "readwrite" && boolField(data, "mcp_allow_destructive", false)
	cur := loadMCPConfig()
	updates := map[string]string{
		"mcp_enabled":           boolStr(enabled),
		"mcp_mode":              mode,
		"mcp_allow_destructive": boolStr(allowDest),
	}
	genToken := ""
	if enabled && cur.token == "" {
		genToken = "mcp_" + db.RandHex(24)
		updates["mcp_token"] = genToken
	}
	_ = db.Get().SetSettingsBatch(updates)
	newCfg := loadMCPConfig()
	db.Get().AddAuditLog("info", "MCP_CONFIG_UPDATED", "", "", security.GetClientIP(r),
		fmt.Sprintf("管理员更新 MCP 配置: enabled=%v, mode=%s, destructive=%v", newCfg.enabled, newCfg.mode, newCfg.allowDestructive))
	msg := "MCP 服务配置已保存生效！"
	if genToken != "" {
		msg += " 已自动生成专属访问令牌，请及时复制保存（离开页面后将脱敏显示）。"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"code": 200,
		"msg":  msg,
		"data": buildAdminMCPPayload(r, newCfg, genToken),
	})
}

func (s *Server) handleAdminMCPRotateToken(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	newToken := "mcp_" + db.RandHex(24)
	db.Get().SetSetting("mcp_token", newToken)
	newCfg := loadMCPConfig()
	db.Get().AddAuditLog("warn", "MCP_TOKEN_ROTATED", "", "", security.GetClientIP(r), "管理员轮换重置了 MCP Bearer 访问令牌，旧令牌已立即失效")
	writeJSON(w, http.StatusOK, map[string]any{
		"code": 200,
		"msg":  "MCP 访问令牌已轮换重置！旧令牌已立即失效，请复制新令牌更新到您的 AI Agent 客户端。",
		"data": buildAdminMCPPayload(r, newCfg, newToken),
	})
}
