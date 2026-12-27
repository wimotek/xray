package server

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"

	"wimotek/hub-go/internal/common"
	"wimotek/hub-go/internal/db"
	"wimotek/hub-go/internal/models"
	"wimotek/hub-go/internal/probe"
	"wimotek/hub-go/internal/security"
)

var pbkMatchRe = regexp.MustCompile(`[A-Za-z0-9_\-]{43}`)

func ctEqual(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func extractNodeToken(r *http.Request, fallback string) string {
	if r != nil {
		if hdr := strings.TrimSpace(r.Header.Get("X-Node-Token")); hdr != "" {
			return hdr
		}
		if auth := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(auth, "Bearer ") {
			if tok := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer ")); tok != "" {
				return tok
			}
		}
	}
	return strings.TrimSpace(fallback)
}

func serializeAgentHealth(raw any) (string, map[string]any) {
	m, ok := raw.(map[string]any)
	if !ok || m == nil {
		return "", nil
	}
	coreAlive := boolField(m, "xray_alive", boolField(m, "core_alive", true))
	parsed := map[string]any{
		"healthy":     boolField(m, "healthy", true),
		"xray_alive":  coreAlive,
		"port_ready":  boolField(m, "port_ready", true),
		"stats_ready": boolField(m, "stats_ready", true),
	}
	if _, has := m["tunnel_connected"]; has && m["tunnel_connected"] != nil {
		parsed["tunnel_connected"] = boolField(m, "tunnel_connected", false)
	}
	if _, has := m["hy2_ready"]; has && m["hy2_ready"] != nil {
		parsed["hy2_ready"] = boolField(m, "hy2_ready", false)
	}
	ct := strings.ToLower(strField(m, "core_type"))
	if ct == "xray" || ct == "singbox" {
		parsed["core_type"] = ct
	}
	b, _ := json.Marshal(parsed)
	return string(b), parsed
}

func normalizeCertSHA256(raw string) string {
	cleaned := strings.ToLower(nonHexPinRe.ReplaceAllString(raw, ""))
	if len(cleaned) == 64 {
		return cleaned
	}
	return ""
}

func parseCoreAndHy2(data map[string]any) (coreType string, hy2Enabled, hy2Port int, hy2SNI string, hy2Insecure int, hy2Pin, hy2Mport string) {
	rawCore := strings.ToLower(strField(data, "core_type"))
	if rawCore == "xray" || rawCore == "singbox" {
		coreType = rawCore
	}
	supportsHy2 := coreType == "xray" || coreType == "singbox"
	if supportsHy2 {
		if boolField(data, "hy2_enabled", false) {
			hy2Enabled = 1
		}
		p := intField(data, "hy2_port", 0)
		if p > 0 && p <= 65535 {
			hy2Port = p
		}
		hy2SNI = strField(data, "hy2_sni")
		if len(hy2SNI) > 255 {
			hy2SNI = hy2SNI[:255]
		}
		hy2Pin = normalizeCertSHA256(strField(data, "hy2_cert_sha256"))
		hy2Mport = common.NormalizeHy2Mport(strField(data, "hy2_mport"))
	}
	if boolField(data, "hy2_insecure", true) {
		hy2Insecure = 1
	}
	return
}

func buildNodeConfigPayload(netMode string, port int, dest string, snis []string, sid, coreType string, hy2Enabled, hy2Port int, hy2SNI string, hy2Insecure int, hy2Mport string, blockCN int, cnBlockApps, cnBlockDomains string) map[string]any {
	if coreType == "" {
		coreType = "xray"
	}
	primarySNI := common.DefaultRealitySNI
	if len(snis) > 0 {
		primarySNI = snis[0]
	}
	return map[string]any{
		"net_mode":         netMode,
		"core_type":        coreType,
		"port":             port,
		"dest":             dest,
		"sni":              primarySNI,
		"server_names":     snis,
		"sid":              sid,
		"hy2_enabled":      hy2Enabled != 0,
		"hy2_port":         hy2Port,
		"hy2_sni":          strings.TrimSpace(hy2SNI),
		"hy2_insecure":     hy2Insecure != 0,
		"hy2_mport":        common.NormalizeHy2Mport(hy2Mport),
		"block_cn":         blockCN != 0,
		"cn_block_apps":    common.NormalizeCNBlockApps(cnBlockApps),
		"cn_block_domains": common.NormalizeCNBlockDomains(cnBlockDomains),
	}
}

func buildTunnelConfig(r *http.Request, nodeID, tunnelUUID string) map[string]any {
	hubHost, hubPort, _ := common.ResolvePublicEndpoint(r)
	return map[string]any{
		"hub_ws_host":   hubHost,
		"hub_ws_port":   hubPort,
		"hub_ws_path":   "/api/tunnel/bridge/" + nodeID,
		"tunnel_uuid":   tunnelUUID,
		"portal_domain": fmt.Sprintf("reverse.%s.hub.internal", nodeID),
	}
}

func (s *Server) handleNodeChallenge(w http.ResponseWriter, r *http.Request) {
	nodeID := strings.TrimSpace(r.URL.Query().Get("node_id"))
	if nodeID == "" && r.Method == http.MethodPost {
		nodeID = strField(decodeJSON(r), "node_id")
	}
	nonce := "xp_chal_" + db.RandHex(16)
	if nodeID != "" {
		if d := db.Get().DB(); d != nil {
			_, _ = d.Exec("UPDATE nodes SET last_challenge_nonce = ? WHERE node_id = ?", nonce, nodeID)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"code":            200,
		"challenge_nonce": nonce,
		"expires_in":      60,
		"algo":            "Ed25519",
	})
}

func (s *Server) handleNodeHeartbeat(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	nodeID := strField(data, "node_id")
	if nodeID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "缺少 node_id"})
		return
	}
	clientKey := strField(data, "node_key")
	bootstrapToken := orDef(strField(data, "bootstrap_token"), clientKey)
	nodeIP := strField(data, "ip")
	nodePort := intField(data, "port", 443)
	rawPBK := strField(data, "pbk")
	sid := strField(data, "sid")
	rawDest := strField(data, "dest")
	rawSNI := strField(data, "sni")
	rawServerNames := strField(data, "server_names")
	nowTS := float64(time.Now().UnixNano()) / 1e9
	nowStr := time.Now().Format("2006-01-02 15:04:05")

	agentHealthJSON, agentHealthMap := serializeAgentHealth(data["health"])
	repCore, repHy2En, repHy2Port, repHy2SNI, repHy2Ins, repHy2Pin, repHy2Mport := parseCoreAndHy2(data)
	repBlockCN := 0
	if _, ok := data["block_cn"]; ok && boolField(data, "block_cn", false) {
		repBlockCN = 1
	}
	repCNBlockApps := common.NormalizeCNBlockApps(strField(data, "cn_block_apps"))
	repCNBlockDomains := common.NormalizeCNBlockDomains(strField(data, "cn_block_domains"))
	effectiveCore := orDef(repCore, "xray")

	sniSrc := rawServerNames
	if sniSrc == "" {
		sniSrc = rawSNI
	}
	snis := common.NormalizeSNIList(sniSrc, 20)
	dest := ""
	if rawDest != "" {
		if strings.Contains(rawDest, ":") {
			dest = rawDest
		} else {
			dest = rawDest + ":443"
		}
	}
	isPlaceholder := common.IsPlaceholderRealityTarget(dest, snis)
	if dest == "" {
		if len(snis) > 0 {
			dest = snis[0] + ":443"
		} else {
			dest = common.DefaultRealityDest
		}
	}
	primarySNI := common.DefaultRealitySNI
	serverNamesStr := primarySNI
	if len(snis) > 0 {
		primarySNI = snis[0]
		serverNamesStr = strings.Join(snis, ",")
	} else {
		snis = []string{common.DefaultRealitySNI}
	}

	pbk := rawPBK
	if len(pbk) != 43 {
		matches := pbkMatchRe.FindAllString(pbk, 2)
		if len(matches) >= 2 {
			pbk = matches[1]
		} else if len(matches) == 1 {
			pbk = matches[0]
		}
	}
	if len(pbk) != 43 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": fmt.Sprintf("公钥格式错误 (原长度: %d)", len(rawPBK))})
		return
	}

	nodePubKey := orDef(strField(data, "node_pubkey"), strField(data, "ed25519_pk"))
	nextNonce := "xp_chal_" + db.RandHex(16)
	sourceIP := security.GetClientIP(r)
	store := db.Get()
	d := store.DB()
	if d == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"code": 503, "msg": "数据库服务暂不可用"})
		return
	}

	// Phase 1: short read outside network probe
	existingNode, err := db.ScanNode(d.QueryRow("SELECT "+db.NodeSelectCols+" FROM nodes WHERE node_id = ? LIMIT 1", nodeID))
	if err != nil {
		// TOFU onboarding
		if !strings.EqualFold(store.GetSetting("tofu_enabled", "true"), "true") {
			store.AddAuditLog("security", "TOFU_ACCESS_DENIED", nodeID, "", orDef(nodeIP, sourceIP),
				fmt.Sprintf("未建档新节点握手被拒：TOFU首次信任总开关已关闭 (来源: %s:%d)", nodeIP, nodePort))
			writeJSON(w, http.StatusForbidden, map[string]any{"code": 403, "msg": "【安全拦截】TOFU 首次信任接入总开关当前已关闭，拒绝任何未知新节点接入！"})
			return
		}
		validClusterToken := strings.TrimSpace(store.GetSetting("cluster_token", ""))
		autoApprove := strings.EqualFold(store.GetSetting("node_auto_approve", "true"), "true")
		strictToken := strings.EqualFold(store.GetSetting("strict_token_only", "false"), "true")

		repMode := strings.ToLower(orDef(strField(data, "net_mode"), "auto"))
		v4In := strField(data, "public_ipv4")
		v6In := strField(data, "public_ipv6")
		if v4In == "" && nodeIP != "" && !strings.Contains(nodeIP, ":") {
			v4In = nodeIP
		}
		if v6In == "" && nodeIP != "" && strings.Contains(nodeIP, ":") {
			v6In = nodeIP
		}
		v4Port := intField(data, "public_ipv4_port", nodePort)
		v6Port := intField(data, "public_ipv6_port", nodePort)

		edgeSvc := probe.Get()
		netMode, probedIP, det := edgeSvc.ProbeNodeNetwork(v4In, v4Port, v6In, v6Port, repMode, sourceIP)
		nodeIP = orDef(probedIP, orDef(nodeIP, orDef(sourceIP, "127.0.0.1")))

		edgeClaims := edgeSvc.VerifyToken(bootstrapToken, nodeIP, nodeID)
		isEdgeTokenValid := edgeClaims != nil
		isClusterTokenValid := ctEqual(bootstrapToken, validClusterToken)

		var isApproved, status int
		var admitReason string
		switch {
		case isEdgeTokenValid || isClusterTokenValid:
			isApproved, status = 1, 1
			if isEdgeTokenValid {
				admitReason = "凭 wimotek-edge-agent 单次防重放令牌准入"
			} else {
				admitReason = "凭有效集群 Token 自动加入"
			}
		case autoApprove && !strictToken:
			isApproved, status = 1, 1
			admitReason = "TOFU 免审核策略自动准入"
		case strictToken:
			store.AddAuditLog("security", "TOKEN_REJECTED", nodeID, "", nodeIP, "严格令牌模式阻断：新节点未携带合法集群引导令牌")
			writeJSON(w, http.StatusForbidden, map[string]any{"code": 403, "msg": "【安全拦截】严格模式已激活：必须提供合法的单次引导令牌 (Join Token)！"})
			return
		default:
			isApproved, status = 0, 0
			admitReason = "进入待审隔离区等待审批"
		}

		assignedKey := "nk_" + db.RandHex(20)
		keyLock := "unlocked"
		if nodePubKey != "" {
			keyLock = "locked"
		}
		tunnelUUID := orDef(strField(data, "tunnel_uuid"), db.NewUUID())
		tunnelStatus := det.NetworkMode
		if netMode == "reverse_wss" {
			tunnelStatus = "connected"
		}

		assignedDest, assignedSNI, assignedSNIStr, assignedSNIs := dest, primarySNI, serverNamesStr, snis
		bareIP := strings.Trim(strings.TrimSpace(nodeIP), "[]")
		existingByAddr, addrErr := db.ScanNode(d.QueryRow(
			"SELECT "+db.NodeSelectCols+" FROM nodes WHERE (ip = ? OR REPLACE(REPLACE(ip,'[',''),']','') = ?) AND port = ? ORDER BY CASE WHEN pending_key='FORCE_RESYNC' THEN 0 ELSE 1 END, id ASC LIMIT 1",
			nodeIP, bareIP, nodePort))

		if addrErr == nil {
			if existingByAddr.TunnelUUID != "" {
				tunnelUUID = existingByAddr.TunnelUUID
			}
			exSNIs := common.GetNodeSNIs(existingByAddr)
			if isPlaceholder {
				if !common.IsPlaceholderRealityTarget(existingByAddr.Dest, exSNIs) && existingByAddr.Dest != "" && len(exSNIs) > 0 {
					assignedDest = existingByAddr.Dest
					if !strings.Contains(assignedDest, ":") {
						assignedDest += ":443"
					}
					assignedSNIs = exSNIs
					assignedSNI = exSNIs[0]
					assignedSNIStr = strings.Join(exSNIs, ",")
				} else {
					assignedDest, assignedSNI, assignedSNIStr, assignedSNIs = common.PickRandomRealityPreset()
				}
			}
			ahVal := existingByAddr.AgentHealth
			if agentHealthJSON != "" {
				ahVal = agentHealthJSON
			}
			_, _ = d.Exec(`UPDATE nodes SET node_id=?, node_key=?, pbk=?, sid=?, status=?, is_approved=?,
				last_heartbeat=?, last_heartbeat_ts=?, agent_health=?, dest=?, sni=?, server_names=?,
				node_public_key=?, key_lock_status=?, last_challenge_nonce=?, net_mode=?, tunnel_uuid=?, tunnel_status=?,
				core_type=?, hy2_enabled=?, hy2_port=?, hy2_sni=?, hy2_insecure=?, hy2_cert_sha256=?, hy2_mport=?, block_cn=?,
				cn_block_apps=?, cn_block_domains=?
				WHERE id=?`,
				nodeID, assignedKey, pbk, sid, status, isApproved,
				nowStr, nowTS, ahVal, assignedDest, assignedSNI, assignedSNIStr,
				nodePubKey, keyLock, nextNonce, netMode, tunnelUUID, tunnelStatus,
				effectiveCore, repHy2En, repHy2Port, repHy2SNI, repHy2Ins, repHy2Pin, repHy2Mport, repBlockCN,
				repCNBlockApps, repCNBlockDomains,
				existingByAddr.ID)
		} else {
			if isPlaceholder {
				assignedDest, assignedSNI, assignedSNIStr, assignedSNIs = common.PickRandomRealityPreset()
			}
			_, _ = d.Exec(`INSERT INTO nodes (node_id, node_key, pending_key, name, ip, port, dest, sni, server_names, pbk, sid,
				status, last_heartbeat, last_heartbeat_ts, agent_health, allow_all, allowed_groups, allowed_users,
				is_approved, node_public_key, key_lock_status, last_challenge_nonce, net_mode, tunnel_uuid, tunnel_status,
				core_type, hy2_enabled, hy2_port, hy2_sni, hy2_insecure, hy2_cert_sha256, hy2_mport, block_cn, cn_block_apps, cn_block_domains)
				VALUES (?, ?, '', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, '', '', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				nodeID, assignedKey, "节点-"+nodeIP, nodeIP, nodePort, assignedDest, assignedSNI, assignedSNIStr, pbk, sid,
				status, nowStr, nowTS, agentHealthJSON,
				isApproved, nodePubKey, keyLock, nextNonce, netMode, tunnelUUID, tunnelStatus,
				effectiveCore, repHy2En, repHy2Port, repHy2SNI, repHy2Ins, repHy2Pin, repHy2Mport, repBlockCN, repCNBlockApps, repCNBlockDomains)
		}

		lvl, evt := "success", "NODE_TOFU_APPROVED"
		if isApproved == 0 {
			lvl, evt = "warn", "NODE_TOFU_QUARANTINED"
		}
		store.AddAuditLog(lvl, evt, nodeID, "", nodeIP, fmt.Sprintf("TOFU 首次接入 (%s): %s，SNI: %s", netMode, admitReason, assignedSNIStr))
		store.InvalidateNodesCache()

		resp := map[string]any{
			"code":              200,
			"msg":               fmt.Sprintf("TOFU 首次接入成功 (%s)！拨测结果: %s", admitReason, det.NetworkMode),
			"tofu_assigned_key": assignedKey,
			"is_approved":       isApproved,
			"key_lock_status":   keyLock,
			"net_mode":          netMode,
			"network_mode":      det.NetworkMode,
			"network_detection": det,
			"challenge_nonce":   nextNonce,
			"node_config":       buildNodeConfigPayload(netMode, nodePort, assignedDest, assignedSNIs, sid, effectiveCore, repHy2En, repHy2Port, repHy2SNI, repHy2Ins, repHy2Mport, repBlockCN, repCNBlockApps, repCNBlockDomains),
		}
		if netMode == "reverse_wss" {
			resp["tunnel_config"] = buildTunnelConfig(r, nodeID, tunnelUUID)
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}

	// Phase 2: Existing node
	if existingNode.IsApproved == 0 {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"code":             403,
			"is_approved":      0,
			"pending_approval": true,
			"msg":              "【隔离拦截】节点尚未获得管理员批准上线。请联系管理员在控制面板审批通过。",
			"challenge_nonce":  nextNonce,
		})
		return
	}
	if existingNode.NodePublicKey != "" && nodePubKey != "" && !ctEqual(existingNode.NodePublicKey, nodePubKey) {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"code": 403,
			"msg":  "【致命安全拦截】公钥变异篡改 (Public Key Mismatch)！与主控锁定的节点身份公钥不匹配，疑似假冒攻击！",
		})
		return
	}

	isCustomDomain := false
	for _, ch := range existingNode.IP {
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') {
			isCustomDomain = true
			break
		}
	}
	saveIP := orDef(nodeIP, existingNode.IP)
	if isCustomDomain {
		saveIP = existingNode.IP
	}

	// Branch: FORCE_RESYNC
	if existingNode.PendingKey == "FORCE_RESYNC" {
		repMode := strings.ToLower(orDef(strField(data, "net_mode"), "auto"))
		v4In := strField(data, "public_ipv4")
		v6In := strField(data, "public_ipv6")
		if v4In == "" && nodeIP != "" && !strings.Contains(nodeIP, ":") {
			v4In = nodeIP
		}
		if v6In == "" && nodeIP != "" && strings.Contains(nodeIP, ":") {
			v6In = nodeIP
		}
		resyncMode, probedIP, det := probe.Get().ProbeNodeNetwork(v4In, intField(data, "public_ipv4_port", nodePort), v6In, intField(data, "public_ipv6_port", nodePort), repMode, sourceIP)
		finalIP := saveIP
		if !isCustomDomain && probedIP != "" {
			finalIP = probedIP
		}
		finalKey := orDef(clientKey, orDef(existingNode.NodeKey, "nk_"+db.RandHex(20)))
		finalSID := orDef(sid, existingNode.SID)
		finalPub := orDef(nodePubKey, existingNode.NodePublicKey)
		finalLock := "unlocked"
		if finalPub != "" {
			finalLock = "locked"
		}
		tStatus := det.NetworkMode
		if resyncMode == "reverse_wss" {
			tStatus = "connected"
		}
		core := existingNode.CoreType
		if repCore != "" {
			core = repCore
		}
		if core == "" {
			core = "xray"
		}
		hy2En, hy2Port, hy2SNI, hy2Ins, hy2Pin, hy2Mport := existingNode.Hy2Enabled, existingNode.Hy2Port, existingNode.Hy2SNI, existingNode.Hy2Insecure, existingNode.Hy2CertSHA256, existingNode.Hy2Mport
		if core == "xray" || core == "singbox" {
			if repHy2Port > 0 {
				hy2En, hy2Port, hy2SNI, hy2Ins = repHy2En, repHy2Port, repHy2SNI, repHy2Ins
			}
			if repHy2Mport != "" {
				hy2Mport = repHy2Mport
			}
			if repHy2Pin != "" {
				hy2Pin = repHy2Pin
			}
		}
		ahVal := existingNode.AgentHealth
		if agentHealthJSON != "" {
			ahVal = agentHealthJSON
		}
		_, _ = d.Exec(`UPDATE nodes SET node_key=?, pending_key='', ip=?, port=?, pbk=?, sid=?, net_mode=?,
			tunnel_status=?, status=1, is_approved=1, last_heartbeat=?, last_heartbeat_ts=?, last_probe='',
			agent_health=?, last_challenge_nonce=?, node_public_key=?, key_lock_status=?,
			core_type=?, hy2_enabled=?, hy2_port=?, hy2_sni=?, hy2_insecure=?, hy2_cert_sha256=?, hy2_mport=? WHERE node_id=?`,
			finalKey, finalIP, nodePort, pbk, finalSID, resyncMode,
			tStatus, nowStr, nowTS, ahVal, nextNonce, finalPub, finalLock,
			core, hy2En, hy2Port, hy2SNI, hy2Ins, hy2Pin, hy2Mport, nodeID)
		store.InvalidateNodesCache()
		existingNode.CoreType = core
		existingNode.Hy2Enabled = hy2En
		existingNode.Hy2Port = hy2Port
		existingNode.Hy2SNI = hy2SNI
		existingNode.Hy2Insecure = hy2Ins
		existingNode.Hy2Mport = hy2Mport
		rSNIs := common.GetNodeSNIs(existingNode)
		rDest := existingNode.Dest
		if rDest == "" {
			rDest = common.DefaultRealityDest
		} else if !strings.Contains(rDest, ":") {
			rDest += ":443"
		}
		resp := map[string]any{
			"code":              200,
			"msg":               "重新接纳完成，公钥与网络策略已重新绑定！",
			"challenge_nonce":   nextNonce,
			"net_mode":          resyncMode,
			"network_mode":      det.NetworkMode,
			"network_detection": det,
			"node_config":       buildNodeConfigPayload(resyncMode, nodePort, rDest, rSNIs, finalSID, core, hy2En, hy2Port, hy2SNI, hy2Ins, hy2Mport, existingNode.BlockCN, existingNode.CNBlockApps, existingNode.CNBlockDomains),
		}
		if clientKey != finalKey {
			resp["tofu_assigned_key"] = finalKey
		}
		if resyncMode == "reverse_wss" {
			resp["tunnel_config"] = buildTunnelConfig(r, nodeID, existingNode.TunnelUUID)
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}

	// Branch: Key rotation
	syncCoreHy2 := func(n *models.Node) {
		if repCore != "" && n.CoreType != repCore {
			n.CoreType = repCore
		}
		if n.CoreType == "" {
			n.CoreType = "xray"
		}
		if n.CoreType == "xray" || n.CoreType == "singbox" {
			if n.Hy2Port == 0 && repHy2Port > 0 {
				n.Hy2Enabled = repHy2En
				n.Hy2Port = repHy2Port
				n.Hy2SNI = repHy2SNI
				n.Hy2Insecure = repHy2Ins
			}
			if n.Hy2Mport == "" && repHy2Mport != "" {
				n.Hy2Mport = repHy2Mport
			}
			if repHy2Pin != "" && n.Hy2CertSHA256 != repHy2Pin {
				n.Hy2CertSHA256 = repHy2Pin
			}
		}
	}
	maybeClearProbe := func(n *models.Node) {
		lp := common.ParseLastProbe(n.LastProbe)
		if lp == nil {
			return
		}
		if h, ok := lp["healthy"].(bool); !ok || h {
			return
		}
		code, _ := lp["status_code"].(string)
		if code != "offline" && code != "heartbeat_lost" && code != "xray_unhealthy" && code != "tunnel_disconnected" {
			return
		}
		if agentHealthMap != nil {
			if v, ok := agentHealthMap["xray_alive"].(bool); ok && !v {
				return
			}
			if v, ok := agentHealthMap["port_ready"].(bool); ok && !v {
				return
			}
			if n.NetMode == "reverse_wss" {
				if v, ok := agentHealthMap["tunnel_connected"].(bool); ok && !v {
					return
				}
			}
		}
		n.LastProbe = ""
	}

	if existingNode.PendingKey != "" && ctEqual(clientKey, existingNode.NodeKey) {
		n := existingNode
		newKey := n.PendingKey
		n.IP = saveIP
		n.PBK = pbk
		if n.SID == "" && sid != "" {
			n.SID = sid
		}
		if agentHealthJSON != "" {
			n.AgentHealth = agentHealthJSON
		}
		if n.NetMode == "reverse_wss" && agentHealthMap != nil {
			if tc, ok := agentHealthMap["tunnel_connected"].(bool); ok {
				if tc {
					n.TunnelStatus = "connected"
				} else {
					n.TunnelStatus = "disconnected"
				}
			}
		}
		syncCoreHy2(&n)
		maybeClearProbe(&n)
		_, _ = d.Exec(`UPDATE nodes SET node_key=?, pending_key='', ip=?, pbk=?, sid=?, status=1, last_heartbeat=?, last_heartbeat_ts=?,
			agent_health=?, tunnel_status=?, last_probe=?, last_challenge_nonce=?,
			core_type=?, hy2_enabled=?, hy2_port=?, hy2_sni=?, hy2_insecure=?, hy2_cert_sha256=?, hy2_mport=? WHERE node_id=?`,
			newKey, n.IP, n.PBK, n.SID, nowStr, nowTS,
			n.AgentHealth, n.TunnelStatus, n.LastProbe, nextNonce,
			n.CoreType, n.Hy2Enabled, n.Hy2Port, n.Hy2SNI, n.Hy2Insecure, n.Hy2CertSHA256, n.Hy2Mport, nodeID)
		store.InvalidateNodesCache()
		writeJSON(w, http.StatusOK, map[string]any{
			"code":            200,
			"msg":             "心跳正常，已同步新密钥",
			"new_node_key":    newKey,
			"challenge_nonce": nextNonce,
		})
		return
	}

	// Branch: Normal heartbeat (never authenticate using the public key alone)
	validClusterToken := strings.TrimSpace(store.GetSetting("cluster_token", ""))
	isClusterRecovery := ctEqual(bootstrapToken, validClusterToken) || ctEqual(clientKey, validClusterToken)
	authOK := ctEqual(clientKey, existingNode.NodeKey) || isClusterRecovery
	if !authOK {
		writeJSON(w, http.StatusForbidden, map[string]any{"code": 403, "msg": "【安全拦截】节点通信凭据校验失败，拒绝服务！"})
		return
	}

	n := existingNode
	prevHB := n.LastHeartbeatTS
	prevHealth := n.AgentHealth
	prevTunnel := n.TunnelStatus
	prevProbe := n.LastProbe
	prevStatus := n.Status
	prevCore := n.CoreType
	prevHy2Sig := fmt.Sprintf("%d:%d:%s:%s:%d:%s:%s", n.Hy2Enabled, n.Hy2Port, n.Hy2SNI, n.SNI, n.Hy2Insecure, n.Hy2CertSHA256, n.Hy2Mport)

	if n.IP == "" {
		n.IP = saveIP
	}
	if n.Port <= 0 {
		n.Port = nodePort
	}
	n.PBK = pbk
	if n.SID == "" {
		n.SID = sid
	}
	if n.Dest == "" || n.ServerNames == "" {
		if isPlaceholder {
			fbDest, fbSNI, fbSNIs, _ := common.PickRandomRealityPreset()
			n.Dest = orDef(n.Dest, fbDest)
			n.SNI = orDef(n.SNI, fbSNI)
			n.ServerNames = orDef(n.ServerNames, fbSNIs)
		} else {
			n.Dest = orDef(n.Dest, dest)
			n.SNI = orDef(n.SNI, primarySNI)
			n.ServerNames = orDef(n.ServerNames, serverNamesStr)
		}
	}
	if agentHealthJSON != "" {
		n.AgentHealth = agentHealthJSON
	}
	if n.NetMode == "reverse_wss" && agentHealthMap != nil {
		if tc, ok := agentHealthMap["tunnel_connected"].(bool); ok {
			if tc {
				n.TunnelStatus = "connected"
			} else {
				n.TunnelStatus = "disconnected"
			}
		}
	}
	syncCoreHy2(&n)
	maybeClearProbe(&n)
	savePub := orDef(n.NodePublicKey, nodePubKey)
	lockStatus := "unlocked"
	if savePub != "" {
		lockStatus = "locked"
	}
	_, _ = d.Exec(`UPDATE nodes SET ip=?, port=?, pbk=?, sid=?, dest=?, sni=?, server_names=?, status=1,
		last_heartbeat=?, last_heartbeat_ts=?, agent_health=?, tunnel_status=?, last_probe=?,
		last_challenge_nonce=?, key_lock_status=?, node_public_key=?,
		core_type=?, hy2_enabled=?, hy2_port=?, hy2_sni=?, hy2_insecure=?, hy2_cert_sha256=?, hy2_mport=? WHERE node_id=?`,
		n.IP, n.Port, n.PBK, n.SID, n.Dest, n.SNI, n.ServerNames,
		nowStr, nowTS, n.AgentHealth, n.TunnelStatus, n.LastProbe,
		nextNonce, lockStatus, savePub,
		n.CoreType, n.Hy2Enabled, n.Hy2Port, n.Hy2SNI, n.Hy2Insecure, n.Hy2CertSHA256, n.Hy2Mport, nodeID)

	curHy2Sig := fmt.Sprintf("%d:%d:%s:%s:%d:%s:%s", n.Hy2Enabled, n.Hy2Port, n.Hy2SNI, n.SNI, n.Hy2Insecure, n.Hy2CertSHA256, n.Hy2Mport)
	if prevHB <= 0 || (nowTS-prevHB) >= 90 || prevStatus != 1 || n.AgentHealth != prevHealth ||
		n.TunnelStatus != prevTunnel || n.LastProbe != prevProbe || n.CoreType != prevCore || curHy2Sig != prevHy2Sig {
		store.InvalidateNodesCache()
	}

	snisOut := common.GetNodeSNIs(n)
	cleanDest := n.Dest
	if !strings.Contains(cleanDest, ":") {
		cleanDest += ":443"
	}
	resp := map[string]any{
		"code":            200,
		"msg":             "心跳正常 (密码学验签通过)",
		"challenge_nonce": nextNonce,
		"key_lock_status": lockStatus,
		"net_mode":        orDef(n.NetMode, "direct"),
		"node_config":     buildNodeConfigPayload(orDef(n.NetMode, "direct"), n.Port, cleanDest, snisOut, n.SID, n.CoreType, n.Hy2Enabled, n.Hy2Port, n.Hy2SNI, n.Hy2Insecure, n.Hy2Mport, n.BlockCN, n.CNBlockApps, n.CNBlockDomains),
	}
	if n.NetMode == "reverse_wss" {
		resp["tunnel_config"] = buildTunnelConfig(r, nodeID, n.TunnelUUID)
	}
	if isClusterRecovery && n.NodeKey != "" && !ctEqual(clientKey, n.NodeKey) {
		resp["tofu_assigned_key"] = n.NodeKey
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleNodeSync(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	nodeID := strings.TrimSpace(q.Get("node_id"))
	token := extractNodeToken(r, q.Get("token"))
	d := db.Get().DB()
	if d == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"code": 503, "msg": "数据库服务暂不可用"})
		return
	}
	n, err := db.ScanNode(d.QueryRow("SELECT "+db.NodeSelectCols+" FROM nodes WHERE node_id = ? LIMIT 1", nodeID))
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]any{"code": 403, "msg": "节点未授权"})
		return
	}
	if !ctEqual(n.NodeKey, token) {
		writeJSON(w, http.StatusForbidden, map[string]any{"code": 403, "msg": "鉴权失败"})
		return
	}
	snis := common.GetNodeSNIs(n)
	cleanDest := n.Dest
	if cleanDest == "" {
		cleanDest = common.DefaultRealityDest
	} else if !strings.Contains(cleanDest, ":") {
		cleanDest += ":443"
	}
	nodeCfg := buildNodeConfigPayload(orDef(n.NetMode, "direct"), n.Port, cleanDest, snis, n.SID, n.CoreType, n.Hy2Enabled, n.Hy2Port, n.Hy2SNI, n.Hy2Insecure, n.Hy2Mport, n.BlockCN, n.CNBlockApps, n.CNBlockDomains)
	if n.IsApproved == 0 || n.Status == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"code": 200, "node_config": nodeCfg, "users": []any{}})
		return
	}
	allUsers := db.Get().GetCachedActiveUsers()
	nowStr := time.Now().Format("2006-01-02 15:04:05")
	allowed := make([]map[string]any, 0, len(allUsers))
	for _, u := range allUsers {
		if common.IsUserQuotaAndTimeValid(u, nowStr) && common.IsUserAllowedForNode(u, n) {
			allowed = append(allowed, map[string]any{
				"id":    u.UUID,
				"flow":  "xtls-rprx-vision",
				"email": u.Email,
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"code":        200,
		"node_config": nodeCfg,
		"users":       allowed,
	})
}

func (s *Server) handleNodeTraffic(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	nodeID := strField(data, "node_id")
	token := extractNodeToken(r, strField(data, "token"))
	if nodeID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "缺少 node_id"})
		return
	}
	aggregated := map[string]int64{}
	var totalBytes int64
	if rawList, ok := data["traffic"].([]any); ok {
		for _, el := range rawList {
			item, ok := el.(map[string]any)
			if !ok {
				continue
			}
			account := orDef(strField(item, "email"), strField(item, "username"))
			inc := int64(floatField(item, "bytes", 0))
			if account != "" && inc > 0 {
				aggregated[account] += inc
				totalBytes += inc
			}
		}
	}

	d := db.Get().DB()
	if d == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"code": 503, "msg": "数据库服务暂不可用"})
		return
	}
	n, err := db.ScanNode(d.QueryRow("SELECT "+db.NodeSelectCols+" FROM nodes WHERE node_id = ? LIMIT 1", nodeID))
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]any{"code": 403, "msg": "节点未登记"})
		return
	}
	if !ctEqual(n.NodeKey, token) {
		writeJSON(w, http.StatusForbidden, map[string]any{"code": 403, "msg": "鉴权失败"})
		return
	}

	type settledItem struct {
		account string
		incMB   float64
	}
	updatedCount := 0
	affected := make([]string, 0, len(aggregated))
	settled := make([]settledItem, 0, len(aggregated))
	if len(aggregated) > 0 {
		tx, txErr := d.Begin()
		if txErr == nil {
			for account, incBytes := range aggregated {
				affected = append(affected, account)
				incMB := math.Round(float64(incBytes)/(1024*1024)*100) / 100
				if incMB < 0.01 {
					incMB = 0.01
				}
				res, err := tx.Exec("UPDATE users SET used_mb = ROUND(COALESCE(used_mb, 0) + ?, 2) WHERE email = ? OR username = ?", incMB, account, account)
				if err == nil {
					if aff, _ := res.RowsAffected(); aff > 0 {
						updatedCount++
						settled = append(settled, settledItem{account: account, incMB: incMB})
					}
				}
			}
			if commitErr := tx.Commit(); commitErr != nil {
				_ = tx.Rollback()
				updatedCount = 0
				settled = nil
			}
		} else {
			for account, incBytes := range aggregated {
				affected = append(affected, account)
				incMB := math.Round(float64(incBytes)/(1024*1024)*100) / 100
				if incMB < 0.01 {
					incMB = 0.01
				}
				res, err := d.Exec("UPDATE users SET used_mb = ROUND(COALESCE(used_mb, 0) + ?, 2) WHERE email = ? OR username = ?", incMB, account, account)
				if err == nil {
					if aff, _ := res.RowsAffected(); aff > 0 {
						updatedCount++
						settled = append(settled, settledItem{account: account, incMB: incMB})
					}
				}
			}
		}
	}

	// Write isolated per-user traffic settlement audit logs
	for _, item := range settled {
		var resolvedUser string
		if err := d.QueryRow("SELECT username FROM users WHERE email = ? OR username = ? LIMIT 1", item.account, item.account).Scan(&resolvedUser); err == nil && resolvedUser != "" {
			db.Get().AddUserAuditLog(
				resolvedUser,
				"traffic",
				"TRAFFIC_SETTLED",
				"info",
				n.IP,
				"",
				n.NodeID,
				n.Name,
				item.incMB,
				"",
				fmt.Sprintf("节点 [%s] 上报流量结算 +%.2f MB", n.Name, item.incMB),
			)
		}
	}

	// Immediately invalidate users cache if any affected account crossed quota or expired
	if len(affected) > 0 {
		nowStr := time.Now().Format("2006-01-02 15:04:05")
		ph := make([]string, len(affected))
		args := make([]any, 0, len(affected)*2+1)
		for i, a := range affected {
			ph[i] = "?"
			args = append(args, a)
		}
		for _, a := range affected {
			args = append(args, a)
		}
		args = append(args, nowStr)
		inClause := strings.Join(ph, ",")
		q := fmt.Sprintf(`SELECT id FROM users WHERE (email IN (%s) OR username IN (%s))
			AND ((traffic_limit_mb > 0 AND COALESCE(used_mb, 0) >= traffic_limit_mb)
			OR (expire_date != '' AND expire_date NOT LIKE '2099%%' AND expire_date < ?)) LIMIT 1`, inClause, inClause)
		var hitID int64
		if d.QueryRow(q, args...).Scan(&hitID) == nil {
			db.Get().InvalidateUsersCache()
		}
	}

	totalMB := math.Round(float64(totalBytes)/(1024*1024)*1000) / 1000
	writeJSON(w, http.StatusOK, map[string]any{
		"code": 200,
		"msg":  fmt.Sprintf("流量同步成功！已结算 %d 位用户 (累计 %.3fMB)", updatedCount, totalMB),
	})
}

func (s *Server) handleGatewaySession(w http.ResponseWriter, r *http.Request) {
	ip := security.GetClientIP(r)
	data := decodeJSON(r)
	authHdr := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	clusterToken := strings.TrimSpace(db.Get().GetSetting("cluster_token", ""))
	if authHdr == "" || clusterToken == "" || !ctEqual(authHdr, clusterToken) {
		if ok, _, _ := security.ConsumeRateLimit("gw_auth_fail", ip, 15, 300, true); !ok {
			writeRateLimit(w, "网关鉴权失败次数过多，已临时限流", 300, 0, 0)
			return
		}
		writeJSON(w, http.StatusUnauthorized, map[string]any{"code": 401, "msg": "未授权的 API 访问：请在 Header 携带合法的 Authorization: Bearer <API_TOKEN>"})
		return
	}
	security.ResetRateCounter("gw_auth_fail", ip, true)

	targetNodeID := strField(data, "node_id")
	prefMode := strField(data, "preferred_mode")
	d := db.Get().DB()
	if d == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"code": 503, "msg": "数据库服务暂不可用"})
		return
	}
	orderRand := "RANDOM()"
	if db.Get().Dialect() == "mysql" {
		orderRand = "RAND()"
	}
	var q string
	var args []any
	if targetNodeID != "" {
		q = "SELECT " + db.NodeSelectCols + " FROM nodes WHERE status = 1 AND is_approved = 1 AND node_id = ? LIMIT 1"
		args = []any{targetNodeID}
	} else if prefMode == "reverse_wss" {
		q = "SELECT " + db.NodeSelectCols + " FROM nodes WHERE status = 1 AND is_approved = 1 AND net_mode = 'reverse_wss' ORDER BY " + orderRand + " LIMIT 1"
	} else {
		q = "SELECT " + db.NodeSelectCols + " FROM nodes WHERE status = 1 AND is_approved = 1 ORDER BY " + orderRand + " LIMIT 1"
	}
	n, err := db.ScanNode(d.QueryRow(q, args...))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"code": 404, "msg": "未匹配到符合条件的在线代理节点 (请检查节点是否在线且已通过准入审批)"})
		return
	}

	isRev := n.NetMode == "reverse_wss"
	hubHost, hubPort, _ := common.ResolvePublicEndpoint(r)
	srv, port, proto, pathVal, tlsVal, pbk := common.FormatHostLiteral(n.IP), n.Port, "vless-reality", "", "reality", n.PBK
	if isRev {
		srv, port, proto, pathVal, tlsVal, pbk = hubHost, hubPort, "vless-wss", "/api/tunnel/bridge/"+n.NodeID, "tls", ""
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"code": 200,
		"msg":  "代理会话凭据已生成",
		"session": map[string]any{
			"session_id": "sess_" + db.RandHex(12),
			"allocated_node": map[string]any{
				"node_id":             n.NodeID,
				"name":                n.Name,
				"net_mode":            orDef(n.NetMode, "direct"),
				"is_nat4_residential": isRev,
				"egress_ip":           n.IP,
				"sni":                 n.SNI,
			},
			"connection": map[string]any{
				"server":     srv,
				"port":       port,
				"protocol":   proto,
				"uuid":       db.NewUUID(),
				"path":       pathVal,
				"sni":        n.SNI,
				"tls":        tlsVal,
				"public_key": pbk,
			},
			"expires_in_seconds": 3600,
		},
	})
}

func checkEdgeAuth(r *http.Request, body map[string]any) bool {
	authHdr := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	clusterToken := strings.TrimSpace(db.Get().GetSetting("cluster_token", ""))
	if ctEqual(authHdr, clusterToken) {
		return true
	}
	u := orDef(strField(body, "admin_user"), r.URL.Query().Get("admin_user"))
	p := orDef(strField(body, "admin_pwd"), r.URL.Query().Get("admin_pwd"))
	return common.CheckAdmin(r, u, p)
}

func (s *Server) handleEdgeIssueToken(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !checkEdgeAuth(r, data) {
		writeJSON(w, http.StatusForbidden, map[string]any{"code": 403, "msg": "无权限：请提供管理员凭证或集群 Bearer 令牌"})
		return
	}
	group := orDef(strField(data, "node_group"), "default")
	ttl := intField(data, "ttl_seconds", 600)
	nodeUUID := strField(data, "node_uuid")
	tok := probe.Get().IssueToken(group, ttl, nodeUUID, strField(data, "allowed_ip_cidr"))
	writeJSON(w, http.StatusOK, map[string]any{
		"code":        200,
		"token":       tok,
		"token_len":   len(tok),
		"ttl_seconds": ttl,
		"node_uuid":   nodeUUID,
		"node_group":  group,
		"msg":         "已基于 wimotek-edge-agent 生成专属 40 字符单次防重放令牌",
	})
}

func (s *Server) handleEdgeAuditLogs(w http.ResponseWriter, r *http.Request) {
	if !checkEdgeAuth(r, map[string]any{}) {
		writeJSON(w, http.StatusForbidden, map[string]any{"code": 403, "msg": "无权限：请提供管理员凭证或集群 Bearer 令牌"})
		return
	}
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n := intField(map[string]any{"limit": raw}, "limit", 100); n > 0 && n <= 2000 {
			limit = n
		}
	}
	logs := probe.Get().ReadAuditLogs(limit)
	writeJSON(w, http.StatusOK, map[string]any{
		"code":        200,
		"total_lines": len(logs),
		"audit_file":  probe.Get().AuditLogPath(),
		"logs":        logs,
	})
}

func (s *Server) handleEdgeCleanAudit(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !checkEdgeAuth(r, data) {
		writeJSON(w, http.StatusForbidden, map[string]any{"code": 403, "msg": "无权限：请提供管理员凭证或集群 Bearer 令牌"})
		return
	}
	keep := intField(data, "keep_lines", 500)
	cleared := probe.Get().CleanAuditLog(keep)
	writeJSON(w, http.StatusOK, map[string]any{
		"code":          200,
		"cleared_lines": cleared,
		"msg":           fmt.Sprintf("审计日志清理完成，保留最近 %d 行", keep),
	})
}

func (s *Server) handleEdgeProbeNetwork(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !checkEdgeAuth(r, data) {
		writeJSON(w, http.StatusForbidden, map[string]any{"code": 403, "msg": "无权限：请提供管理员凭证或集群 Bearer 令牌"})
		return
	}
	nodeID := strField(data, "node_id")
	applyRes := boolField(data, "apply", false)
	v4 := orDef(strField(data, "public_ipv4"), strField(data, "ipv4"))
	v6 := orDef(strField(data, "public_ipv6"), strField(data, "ipv6"))
	v4Port := intField(data, "public_ipv4_port", intField(data, "port", 443))
	v6Port := intField(data, "public_ipv6_port", intField(data, "port", 443))
	prefMode := orDef(strField(data, "net_mode"), "auto")

	if nodeID != "" && v4 == "" && v6 == "" {
		n, err := db.ScanNode(db.Get().DB().QueryRow("SELECT "+db.NodeSelectCols+" FROM nodes WHERE node_id = ? LIMIT 1", nodeID))
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"code": 404, "msg": "节点不存在"})
			return
		}
		stored := strings.Trim(strings.TrimSpace(n.IP), "[]")
		if strings.Contains(stored, ":") {
			v6 = stored
			if v6Port <= 0 {
				v6Port = n.Port
			}
		} else if stored != "" {
			v4 = stored
			if v4Port <= 0 {
				v4Port = n.Port
			}
		}
	}

	netMode, bestIP, det := probe.Get().ProbeNodeNetwork(v4, v4Port, v6, v6Port, prefMode, "")
	if applyRes && nodeID != "" {
		tStatus := det.NetworkMode
		if netMode == "reverse_wss" {
			tStatus = "connected"
		}
		_, _ = db.Get().DB().Exec("UPDATE nodes SET net_mode = ?, tunnel_status = ? WHERE node_id = ?", netMode, tStatus, nodeID)
		db.Get().InvalidateNodesCache()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"code":          200,
		"xray_net_mode": netMode,
		"best_ip":       bestIP,
		"applied":       applyRes && nodeID != "",
		"detection":     det,
	})
}
