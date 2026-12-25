package server

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"html"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"wimotek/hub-go/internal/common"
	"wimotek/hub-go/internal/db"
	"wimotek/hub-go/internal/models"
	"wimotek/hub-go/internal/notify"
	"wimotek/hub-go/internal/probe"
)

var nonHexPinRe = regexp.MustCompile(`[^0-9a-fA-F]`)

var (
	auditCacheMu    sync.RWMutex
	auditCache      []models.AuditLog
	auditCacheLimit int
	auditCacheExp   time.Time
)

func listAuditLogs(limit int) []models.AuditLog {
	if limit <= 0 {
		limit = 150
	}
	now := time.Now()
	auditCacheMu.RLock()
	if auditCache != nil && auditCacheLimit >= limit && now.Before(auditCacheExp) {
		n := limit
		if len(auditCache) < n {
			n = len(auditCache)
		}
		out := make([]models.AuditLog, n)
		copy(out, auditCache[:n])
		auditCacheMu.RUnlock()
		return out
	}
	auditCacheMu.RUnlock()

	d := db.Get().DB()
	if d == nil {
		return []models.AuditLog{}
	}
	rows, err := d.Query("SELECT id, COALESCE(level,'info'), COALESCE(event_type,''), COALESCE(node_id,''), COALESCE(node_name,''), COALESCE(ip,''), COALESCE(message,''), COALESCE(created_at,'') FROM audit_logs ORDER BY id DESC LIMIT ?", limit)
	if err != nil {
		return []models.AuditLog{}
	}
	defer rows.Close()
	out := []models.AuditLog{}
	for rows.Next() {
		var a models.AuditLog
		if rows.Scan(&a.ID, &a.Level, &a.EventType, &a.NodeID, &a.NodeName, &a.IP, &a.Message, &a.CreatedAt) == nil {
			out = append(out, a)
		}
	}
	cp := make([]models.AuditLog, len(out))
	copy(cp, out)
	auditCacheMu.Lock()
	auditCache = cp
	auditCacheLimit = limit
	auditCacheExp = now.Add(5 * time.Second)
	auditCacheMu.Unlock()
	return out
}

func (s *Server) handleAdminData(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	scope := strings.ToLower(strField(data, "scope"))
	nodesOnly := scope == "nodes"

	store := db.Get()
	allNodes := store.ListAllNodes()
	auditLogs := listAuditLogs(150)
	hubHost, hubPort, hostPrefix := common.ResolvePublicEndpoint(r)
	nowTS := float64(time.Now().UnixNano()) / 1e9

	enrichedNodes := make([]map[string]any, 0, len(allNodes))
	for _, n := range allNodes {
		enrichedNodes = append(enrichedNodes, common.EnrichNodeMap(n, nowTS))
	}

	clusterCfg := store.GetSettingsBatch(map[string]string{
		"cluster_token":     "",
		"node_auto_approve": "true",
		"tofu_enabled":      "true",
	})
	clusterInfo := map[string]any{
		"cluster_token": clusterCfg["cluster_token"],
		"tofu_enabled":  strings.EqualFold(clusterCfg["tofu_enabled"], "true"),
		"auto_approve":  strings.EqualFold(clusterCfg["node_auto_approve"], "true"),
		"panel_url":     hostPrefix,
	}

	if nodesOnly {
		writeJSON(w, http.StatusOK, map[string]any{
			"code":            200,
			"server_ts":       nowTS,
			"nodes":           enrichedNodes,
			"audit_logs":      auditLogs,
			"reality_presets": common.GetRealityPresets(),
			"cn_app_presets":  common.CNAppPresets,
			"cluster_info":    clusterInfo,
		})
		return
	}

	d := store.DB()
	cards := []models.Card{}
	if rows, err := d.Query("SELECT code, traffic_gb, days, is_used, used_by, COALESCE(created_at,''), COALESCE(used_at,''), COALESCE(is_monthly,0) FROM cards ORDER BY created_at DESC LIMIT 200"); err == nil {
		defer rows.Close()
		for rows.Next() {
			var c models.Card
			var usedBy sql.NullString
			if rows.Scan(&c.Code, &c.TrafficGB, &c.Days, &c.IsUsed, &usedBy, &c.CreatedAt, &c.UsedAt, &c.IsMonthly) == nil {
				if usedBy.Valid {
					v := usedBy.String
					c.UsedBy = &v
				}
				cards = append(cards, c)
			}
		}
	}

	var rawUsers []models.User
	if rows, err := d.Query("SELECT " + db.UserSelectCols + " FROM users"); err == nil {
		defer rows.Close()
		for rows.Next() {
			if u, err := db.ScanUser(rows); err == nil {
				rawUsers = append(rawUsers, u)
			}
		}
	}

	type nodeTemplate struct {
		id          int64
		nodeID      string
		name        string
		ip          string
		port        int
		pbk         string
		sid         string
		sni         string
		serverNames []string
		linkSuffix  string
		coreType    string
		hy2Enabled  int
		hy2Port     int
		hy2Suffix   string
	}
	templates := make([]nodeTemplate, 0, len(allNodes))
	for _, n := range allNodes {
		if len(n.PBK) != 43 {
			continue
		}
		snis := common.GetNodeSNIs(n)
		chosenSNI := snis[0]
		var linkSuffix string
		if n.NetMode == "reverse_wss" {
			wsPath := url.QueryEscape("/api/tunnel/bridge/" + n.NodeID)
			remark := url.QueryEscape(n.Name + " [WSS反穿]")
			linkSuffix = fmt.Sprintf("@%s:%d?security=tls&encryption=none&headerType=none&type=ws&host=%s&path=%s&sni=%s#%s",
				hubHost, hubPort, hubHost, wsPath, hubHost, remark)
		} else {
			cleanSNI := strings.Split(chosenSNI, ":")[0]
			fmtHost := common.FormatHostLiteral(n.IP)
			remark := url.QueryEscape(n.Name)
			linkSuffix = fmt.Sprintf("@%s:%d?security=reality&encryption=none&pbk=%s&headerType=none&fp=chrome&type=tcp&flow=xtls-rprx-vision&sni=%s&sid=%s#%s",
				fmtHost, n.Port, n.PBK, cleanSNI, n.SID, remark)
		}
		core := strings.ToLower(strings.TrimSpace(n.CoreType))
		if core == "" {
			core = "xray"
		}
		hy2Suffix := ""
		if n.NetMode != "reverse_wss" && (core == "xray" || core == "singbox") && n.Hy2Enabled == 1 && n.Hy2Port > 0 {
			fmtHost := common.FormatHostLiteral(n.IP)
			hy2SNI := strings.TrimSpace(n.Hy2SNI)
			if hy2SNI == "" {
				hy2SNI = chosenSNI
			}
			ins := 0
			if n.Hy2Insecure != 0 {
				ins = 1
			}
			pin := strings.ToLower(nonHexPinRe.ReplaceAllString(n.Hy2CertSHA256, ""))
			mport := common.NormalizeHy2Mport(n.Hy2Mport)
			parts := []string{"sni=" + url.QueryEscape(hy2SNI)}
			if mport != "" {
				parts = append(parts, "mport="+mport)
			}
			if ins == 1 && len(pin) == 64 {
				parts = append(parts, "pinSHA256="+pin, "insecure=0")
			} else {
				parts = append(parts, fmt.Sprintf("insecure=%d", ins))
			}
			hy2Suffix = fmt.Sprintf("@%s:%d?%s#%s", fmtHost, n.Hy2Port, strings.Join(parts, "&"), url.QueryEscape(n.Name+" [Hy2-UDP]"))
		}
		templates = append(templates, nodeTemplate{
			id: n.ID, nodeID: n.NodeID, name: n.Name, ip: n.IP, port: n.Port,
			pbk: n.PBK, sid: n.SID, sni: chosenSNI, serverNames: snis,
			linkSuffix: linkSuffix, coreType: core, hy2Enabled: n.Hy2Enabled,
			hy2Port: n.Hy2Port, hy2Suffix: hy2Suffix,
		})
	}

	users := make([]map[string]any, 0, len(rawUsers))
	for _, u := range rawUsers {
		links := make([]map[string]any, 0, len(templates))
		for _, nt := range templates {
			hy2Link := ""
			if nt.hy2Suffix != "" {
				hy2Link = "hysteria2://" + u.UUID + nt.hy2Suffix
			}
			links = append(links, map[string]any{
				"id": nt.id, "node_id": nt.nodeID, "name": nt.name, "ip": nt.ip, "port": nt.port,
				"pbk": nt.pbk, "sid": nt.sid, "sni": nt.sni, "server_names": nt.serverNames,
				"selected_sni": nt.sni, "core_type": nt.coreType, "hy2_enabled": nt.hy2Enabled,
				"hy2_port": nt.hy2Port, "link": "vless://" + u.UUID + nt.linkSuffix, "hy2_link": hy2Link,
			})
		}
		users = append(users, map[string]any{
			"username": u.Username, "email": u.Email, "traffic_limit_mb": u.TrafficLimitMB,
			"used_mb": math.Round(u.UsedMB*100) / 100, "expire_date": u.ExpireDate,
			"role": u.Role, "uuid": u.UUID, "status": u.Status, "notify_type": u.NotifyType,
			"is_monthly": u.IsMonthly, "reset_day": u.ResetDay, "user_group": u.UserGroup,
			"sub_url":    fmt.Sprintf("%s/api/sub?token=%s", hostPrefix, u.UUID),
			"node_links": links,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"code":            200,
		"server_ts":       nowTS,
		"cards":           cards,
		"users":           users,
		"nodes":           enrichedNodes,
		"audit_logs":      auditLogs,
		"reality_presets": common.GetRealityPresets(),
		"cn_app_presets":  common.CNAppPresets,
		"cluster_info":    clusterInfo,
	})
}

func (s *Server) handleAdminClusterTokenGet(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if !common.CheckAdmin(r, q.Get("admin_user"), q.Get("admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	cfg := db.Get().GetSettingsBatch(map[string]string{
		"cluster_token":     "",
		"tofu_enabled":      "true",
		"node_auto_approve": "true",
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"code":          200,
		"cluster_token": cfg["cluster_token"],
		"tofu_enabled":  strings.EqualFold(cfg["tofu_enabled"], "true"),
		"auto_approve":  strings.EqualFold(cfg["node_auto_approve"], "true"),
	})
}

func (s *Server) handleAdminClusterTokenPost(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	if strField(data, "action") == "regenerate" {
		newToken := "ctk_" + db.RandHex(16)
		db.Get().SetSetting("cluster_token", newToken)
		writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": "集群引导令牌已轮换重置！旧令牌已立即失效。", "cluster_token": newToken})
		return
	}
	if _, ok := data["tofu_enabled"]; ok {
		val := boolStr(boolField(data, "tofu_enabled", true))
		db.Get().SetSetting("tofu_enabled", val)
		tip := "TOFU 首次信任总开关已开启"
		if val == "false" {
			tip = "TOFU 首次信任总开关已关闭，任何未知新节点将被拒接入"
		}
		writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": tip})
		return
	}
	if _, ok := data["auto_approve"]; ok {
		val := boolStr(boolField(data, "auto_approve", true))
		db.Get().SetSetting("node_auto_approve", val)
		tip := "免审上线已开启，新节点可免审直连"
		if val == "false" {
			tip = "零信任隔离模式已开启，新节点需审批通过后方可激活服务"
		}
		writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": tip})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "未知操作"})
}

func (s *Server) handleAdminNodeApprove(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	nodeID := strField(data, "node_id")
	_, _ = db.Get().DB().Exec("UPDATE nodes SET is_approved = 1, status = 1, last_probe = '' WHERE node_id = ?", nodeID)
	db.Get().InvalidateNodesCache()
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": fmt.Sprintf("节点 [%s] 审核批准通过！已解除隔离并激活上线服务。", nodeID)})
}

func (s *Server) handleAdminNodeSaveConfig(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	nodeID := strField(data, "node_id")
	name := strField(data, "name")
	ip := strField(data, "ip")
	port := intField(data, "port", 443)
	rawDest := orDef(strField(data, "dest"), common.DefaultRealityDest)
	rawServerNames := strField(data, "server_names")
	rawSNI := orDef(strField(data, "sni"), common.DefaultRealitySNI)
	sid := strField(data, "sid")
	nodeKey := strField(data, "node_key")

	dest := rawDest
	if !strings.Contains(dest, ":") {
		dest += ":443"
	}
	sniSrc := rawServerNames
	if sniSrc == "" {
		sniSrc = rawSNI
	}
	snis := common.NormalizeSNIList(sniSrc, 20)
	primarySNI := common.DefaultRealitySNI
	serverNamesStr := primarySNI
	if len(snis) > 0 {
		primarySNI = snis[0]
		serverNamesStr = strings.Join(snis, ",")
	}

	d := db.Get().DB()
	n, err := db.ScanNode(d.QueryRow("SELECT "+db.NodeSelectCols+" FROM nodes WHERE node_id = ? LIMIT 1", nodeID))
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"code": 404, "msg": "未找到对应节点"})
		return
	}
	if n.SID != "" {
		sid = n.SID
	}
	if n.NodeKey != "" {
		nodeKey = n.NodeKey
	}
	blockCN := n.BlockCN
	if _, ok := data["block_cn"]; ok {
		if boolField(data, "block_cn", false) {
			blockCN = 1
		} else {
			blockCN = 0
		}
	}
	cnBlockApps := n.CNBlockApps
	if rawApps, ok := data["cn_block_apps"]; ok && rawApps != nil {
		switch v := rawApps.(type) {
		case []any:
			parts := make([]string, 0, len(v))
			for _, it := range v {
				if s := strings.TrimSpace(fmt.Sprint(it)); s != "" {
					parts = append(parts, s)
				}
			}
			cnBlockApps = common.NormalizeCNBlockApps(strings.Join(parts, ","))
		case string:
			cnBlockApps = common.NormalizeCNBlockApps(v)
		}
	}
	cnBlockDomains := n.CNBlockDomains
	if _, ok := data["cn_block_domains"]; ok {
		cnBlockDomains = common.NormalizeCNBlockDomains(strField(data, "cn_block_domains"))
	}
	hy2Enabled := n.Hy2Enabled
	if _, ok := data["hy2_enabled"]; ok {
		if boolField(data, "hy2_enabled", false) {
			hy2Enabled = 1
		} else {
			hy2Enabled = 0
		}
	}
	hy2Port := n.Hy2Port
	if rawP := strField(data, "hy2_port"); rawP != "" {
		pVal := intField(data, "hy2_port", hy2Port)
		if pVal >= 0 && pVal <= 65535 {
			hy2Port = pVal
		}
	}
	hy2SNI := n.Hy2SNI
	if _, ok := data["hy2_sni"]; ok {
		sni := strField(data, "hy2_sni")
		if len(sni) > 255 {
			sni = sni[:255]
		}
		hy2SNI = sni
	}
	hy2Insecure := n.Hy2Insecure
	if _, ok := data["hy2_insecure"]; ok {
		if boolField(data, "hy2_insecure", true) {
			hy2Insecure = 1
		} else {
			hy2Insecure = 0
		}
	}
	hy2Mport := n.Hy2Mport
	if _, ok := data["hy2_mport"]; ok {
		rawMP := strField(data, "hy2_mport")
		if rawMP == "" {
			hy2Mport = ""
		} else {
			norm := common.NormalizeHy2Mport(rawMP)
			if norm == "" {
				writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "Hysteria2 跳跃端口格式无效，请填写如 20000-30000 或留空"})
				return
			}
			hy2Mport = norm
		}
	}

	if hy2Enabled == 1 {
		if hy2Port <= 0 {
			hy2Port = port
			if hy2Port <= 0 {
				hy2Port = 443
			}
		}
		if strings.TrimSpace(hy2SNI) == "" {
			hy2SNI = "www.bing.com"
		}
	}

	_, _ = d.Exec(`UPDATE nodes SET name=?, ip=?, port=?, dest=?, sni=?, server_names=?, sid=?, node_key=?,
		block_cn=?, cn_block_apps=?, cn_block_domains=?, hy2_enabled=?, hy2_port=?, hy2_sni=?, hy2_insecure=?, hy2_mport=?, last_probe=''
		WHERE node_id = ?`,
		name, ip, port, dest, primarySNI, serverNamesStr, sid, nodeKey,
		blockCN, cnBlockApps, cnBlockDomains, hy2Enabled, hy2Port, hy2SNI, hy2Insecure, hy2Mport, nodeID)
	db.Get().InvalidateNodesCache()
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": "节点网络配置已保存！"})
}

func (s *Server) handleAdminNodeSavePermission(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	nodeID := strField(data, "node_id")
	status := intField(data, "status", 1)
	allowAll := intField(data, "allow_all", 1)
	allowedGroups := strField(data, "allowed_groups")
	allowedUsers := strField(data, "allowed_users")

	_, _ = db.Get().DB().Exec("UPDATE nodes SET status=?, allow_all=?, allowed_groups=?, allowed_users=? WHERE node_id=?",
		status, allowAll, allowedGroups, allowedUsers, nodeID)
	db.Get().InvalidateNodesCache()
	actionText := "🟢 已启动并生效"
	if status != 1 {
		actionText = "🛑 已停止并阻断"
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": fmt.Sprintf("节点运行权限策略已保存 (%s)！", actionText)})
}

func (s *Server) handleAdminNodesList(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	nowTS := float64(time.Now().UnixNano()) / 1e9
	allNodes := db.Get().ListAllNodes()
	out := make([]map[string]any, 0, len(allNodes))
	for _, n := range allNodes {
		out = append(out, common.EnrichNodeMap(n, nowTS))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"code":            200,
		"server_ts":       nowTS,
		"data":            out,
		"reality_presets": common.GetRealityPresets(),
	})
}

func (s *Server) handleAdminSNIPresets(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	action := strings.ToLower(orDef(strField(data, "action"), "list"))
	presets := common.GetRealityPresets()

	switch action {
	case "list":
		writeJSON(w, http.StatusOK, map[string]any{"code": 200, "data": presets})
	case "add":
		rawSNIs := strField(data, "server_names")
		if rawSNIs == "" {
			rawSNIs = strField(data, "sni")
		}
		snis := common.NormalizeSNIList(rawSNIs, 20)
		if len(snis) == 0 {
			writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "SNI 域名格式无效，请输入有效域名（多 SNI 用逗号分隔，如 www.apple.com,apple.com）"})
			return
		}
		primary := snis[0]
		dest := common.NormalizeRealityDest(strField(data, "dest"), primary)
		if dest == "" {
			writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "回落目标 (dest) 格式无效"})
			return
		}
		label := strField(data, "label")
		if len(label) > 48 {
			label = label[:48]
		}
		region := strField(data, "region")
		if len(region) > 32 {
			region = region[:32]
		}
		newKey := dest + "|" + strings.Join(snis, ",")
		for _, item := range presets {
			itemSNIs := common.NormalizeSNIList(strings.Join(item.ServerNames, ","), 20)
			if len(itemSNIs) == 0 {
				itemSNIs = common.NormalizeSNIList(item.SNI, 20)
			}
			fb := ""
			if len(itemSNIs) > 0 {
				fb = itemSNIs[0]
			}
			itemDest := common.NormalizeRealityDest(item.Dest, fb)
			if itemDest+"|"+strings.Join(itemSNIs, ",") == newKey {
				writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": fmt.Sprintf("该 SNI 组 [%s] 已存在于列表中", strings.Join(snis, ","))})
				return
			}
		}
		presets = append(presets, common.RealityPreset{SNI: primary, ServerNames: snis, Dest: dest, Label: label, Region: region})
		saved := common.SaveRealityPresets(presets)
		writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": fmt.Sprintf("已新增 SNI 组（%d 个域名）：%s", len(snis), strings.Join(snis, ", ")), "data": saved})
	case "delete":
		targetKey := strings.ToLower(strField(data, "key"))
		targetSNI := common.NormalizeSNIDomain(strField(data, "sni"))
		if targetSNI == "" {
			targetSNI = strings.ToLower(strField(data, "sni"))
		}
		targetDest := strings.ToLower(strField(data, "dest"))
		if targetKey == "" && targetSNI == "" && targetDest == "" {
			writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "请指定要删除的 SNI 预设"})
			return
		}
		var remaining []common.RealityPreset
		for _, item := range presets {
			itemSNIs := common.NormalizeSNIList(strings.Join(item.ServerNames, ","), 20)
			if len(itemSNIs) == 0 {
				itemSNIs = common.NormalizeSNIList(item.SNI, 20)
			}
			fb := ""
			if len(itemSNIs) > 0 {
				fb = itemSNIs[0]
			}
			itemDest := strings.ToLower(common.NormalizeRealityDest(item.Dest, fb))
			itemKey := itemDest + "|" + strings.Join(itemSNIs, ",")
			match := false
			if targetKey != "" && itemKey == targetKey {
				match = true
			} else if targetDest != "" && targetSNI != "" {
				match = itemDest == targetDest && strings.ToLower(strings.TrimSpace(item.SNI)) == targetSNI
			} else if targetSNI != "" {
				match = strings.ToLower(strings.TrimSpace(item.SNI)) == targetSNI
			}
			if !match {
				remaining = append(remaining, item)
			}
		}
		if len(remaining) == len(presets) {
			writeJSON(w, http.StatusOK, map[string]any{"code": 404, "msg": "列表中未找到对应的 SNI 预设"})
			return
		}
		if len(remaining) == 0 {
			writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "至少需要保留 1 组可用 SNI，无法全部清空"})
			return
		}
		saved := common.SaveRealityPresets(remaining)
		writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": "已从全局列表删除该 SNI 预设", "data": saved})
	case "reset":
		saved := common.SaveRealityPresets(nil)
		writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": "已恢复内置安全默认多 SNI 列表", "data": saved})
	default:
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "未知操作"})
	}
}

func (s *Server) handleAdminSNIVerify(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	rawSNIs := strField(data, "server_names")
	if rawSNIs == "" {
		rawSNIs = strField(data, "sni")
	}
	res := common.VerifyRealitySNITarget(rawSNIs, strField(data, "dest"), 4500*time.Millisecond)
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "data": res})
}

func (s *Server) handleAdminNodesPing(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	targetID := strField(data, "node_id")
	d := db.Get().DB()
	var snapshots []models.Node
	var rows *sql.Rows
	var err error
	if targetID != "" {
		rows, err = d.Query("SELECT "+db.NodeSelectCols+" FROM nodes WHERE node_id = ?", targetID)
	} else {
		rows, err = d.Query("SELECT " + db.NodeSelectCols + " FROM nodes ORDER BY id ASC")
	}
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			if n, err2 := db.ScanNode(rows); err2 == nil {
				snapshots = append(snapshots, n)
			}
		}
	}

	nowTS := float64(time.Now().UnixNano()) / 1e9
	results := make(map[string]map[string]any, len(snapshots))
	tunnelUpdates := make(map[string]string)
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 16)
	svc := probe.Get()

	for _, n := range snapshots {
		netMode := n.NetMode
		if netMode == "" {
			netMode = "direct"
		}
		hbAge := common.ComputeHeartbeatAgeSec(n, nowTS)
		hbAlive := hbAge != nil && *hbAge <= common.HeartbeatOnlineSec
		ah := common.ParseAgentHealth(n.AgentHealth)
		var agentXrayOK *bool
		var agentTunnelOK *bool
		if ah != nil {
			xOK := true
			if v, ok := ah["xray_alive"].(bool); ok && !v {
				xOK = false
			}
			if v, ok := ah["core_alive"].(bool); ok && !v {
				xOK = false
			}
			if v, ok := ah["port_ready"].(bool); ok && !v {
				xOK = false
			}
			agentXrayOK = &xOK
			if v, ok := ah["tunnel_connected"].(bool); ok {
				tv := v
				agentTunnelOK = &tv
			}
		}
		coreLabel := "Xray"
		if strings.EqualFold(n.CoreType, "singbox") {
			coreLabel = "Sing-box"
		}

		if netMode == "reverse_wss" {
			statusCode, reason, healthy := "online", "心跳正常且 WSS 反向隧道健康", true
			var rtt any = 0.0
			switch {
			case !hbAlive:
				statusCode, reason, healthy, rtt = "offline", "节点心跳超时失联", false, nil
			case agentXrayOK != nil && !*agentXrayOK:
				statusCode, reason, healthy, rtt = "xray_unhealthy", fmt.Sprintf("节点有心跳，但 %s 进程或本地端口异常", coreLabel), false, nil
			case agentTunnelOK != nil && !*agentTunnelOK:
				statusCode, reason, healthy, rtt = "tunnel_disconnected", "节点有心跳，但 WSS 反向隧道未连接", false, nil
			}
			mu.Lock()
			results[n.NodeID] = map[string]any{
				"healthy": healthy, "reachable": healthy, "status_code": statusCode, "reason": reason,
				"hb_alive": hbAlive, "hb_age_sec": hbAge, "agent_health": ah,
				"tcp_ok": nil, "tcp_rtt_ms": nil, "tls_ok": nil, "tls_rtt_ms": nil, "tls_error": "",
				"rtt_ms": rtt, "net_mode": "reverse_wss", "network_mode": "reverse_tunnel",
				"ipv4_reachable": false, "ipv6_reachable": false, "recommended_endpoint": nil,
				"last_heartbeat": n.LastHeartbeat,
			}
			mu.Unlock()
			continue
		}

		wg.Add(1)
		sem <- struct{}{}
		go func(node models.Node, hbAlive bool, hbAge *int, ah map[string]any, agentXrayOK *bool) {
			defer wg.Done()
			defer func() { <-sem }()
			snis := common.GetNodeSNIs(node)
			primarySNI := snis[0]
			port := node.Port
			if port <= 0 {
				port = 443
			}
			ip := strings.TrimSpace(node.IP)
			tcpOK, tcpRTT, det := svc.ProbeHostEndpoint(ip, port)
			tlsOK := false
			var tlsRTT *float64
			tlsErr := "TCP 端口不可达"
			if tcpOK {
				targetHost := ip
				if det.IPv4Reachable && det.IPv4 != nil && det.IPv4.Host != "" {
					targetHost = det.IPv4.Host
				} else if det.IPv6Reachable && det.IPv6 != nil && det.IPv6.Host != "" {
					targetHost = det.IPv6.Host
				}
				tlsOK, tlsRTT, tlsErr = svc.ProbeTLSHandshake(targetHost, port, primarySNI)
			}

			var statusCode, reason string
			healthy := false
			switch {
			case !hbAlive && !tcpOK:
				statusCode, reason = "offline", "节点心跳失联且公网端口不可达"
			case !hbAlive && tcpOK && !tlsOK:
				statusCode, reason = "tls_failed", "心跳已断连，且端口仅 TCP 有响应但 "+tlsErr
			case !hbAlive && tcpOK && tlsOK:
				statusCode, reason = "heartbeat_lost", "端口 TLS 有响应但节点心跳已断连（守护进程异常或 IP 已变更）"
			case agentXrayOK != nil && !*agentXrayOK:
				statusCode, reason = "xray_unhealthy", "节点心跳在线，但节点自检报告代理内核进程或本地端口异常"
			case !tcpOK:
				statusCode, reason = "port_unreachable", "节点心跳正常，但 Hub 无法连通其公网代理端口"
			case !tlsOK:
				statusCode, reason = "tls_failed", "TCP 握手成功，但 "+tlsErr
			default:
				statusCode, reason, healthy = "online", "心跳活跃 + TCP/TLS REALITY 握手全部正常", true
			}

			rtt := tcpRTT
			if tlsOK {
				rtt = tlsRTT
			}
			mu.Lock()
			tunnelUpdates[node.NodeID] = det.NetworkMode
			results[node.NodeID] = map[string]any{
				"healthy": healthy, "reachable": tcpOK && tlsOK, "status_code": statusCode, "reason": reason,
				"hb_alive": hbAlive, "hb_age_sec": hbAge, "agent_health": ah,
				"tcp_ok": tcpOK, "tcp_rtt_ms": tcpRTT, "tls_ok": tlsOK, "tls_rtt_ms": tlsRTT, "tls_error": tlsErr,
				"rtt_ms": rtt, "net_mode": orDef(node.NetMode, "direct"), "network_mode": det.NetworkMode,
				"ipv4_reachable": det.IPv4Reachable, "ipv6_reachable": det.IPv6Reachable,
				"recommended_endpoint": det.RecommendedEndpoint, "last_heartbeat": node.LastHeartbeat,
			}
			mu.Unlock()
		}(n, hbAlive, hbAge, ah, agentXrayOK)
	}
	wg.Wait()

	doneTS := float64(time.Now().UnixNano()) / 1e9
	for nid, resItem := range results {
		reason := fmt.Sprint(resItem["reason"])
		if len([]rune(reason)) > 120 {
			reason = string([]rune(reason)[:120])
		}
		tlsErr := fmt.Sprint(resItem["tls_error"])
		if len([]rune(tlsErr)) > 80 {
			tlsErr = string([]rune(tlsErr)[:80])
		}
		rec := map[string]any{
			"healthy":     resItem["healthy"],
			"status_code": resItem["status_code"],
			"reason":      reason,
			"net_mode":    resItem["net_mode"],
			"tcp_ok":      resItem["tcp_ok"],
			"tcp_rtt_ms":  resItem["tcp_rtt_ms"],
			"tls_ok":      resItem["tls_ok"],
			"tls_rtt_ms":  resItem["tls_rtt_ms"],
			"tls_error":   tlsErr,
			"rtt_ms":      resItem["rtt_ms"],
			"ts":          math.Round(doneTS*100) / 100,
		}
		b, _ := json.Marshal(rec)
		lpStr := string(b)
		if len(lpStr) > 500 {
			lpStr = lpStr[:500]
		}
		if tsVal, ok := tunnelUpdates[nid]; ok {
			_, _ = d.Exec("UPDATE nodes SET tunnel_status = ?, last_probe = ? WHERE node_id = ?", tsVal, lpStr, nid)
		} else {
			_, _ = d.Exec("UPDATE nodes SET last_probe = ? WHERE node_id = ?", lpStr, nid)
		}
	}
	db.Get().InvalidateNodesCache()

	var updatedNodes []models.Node
	if targetID != "" {
		if r2, err2 := d.Query("SELECT "+db.NodeSelectCols+" FROM nodes WHERE node_id = ?", targetID); err2 == nil {
			defer r2.Close()
			for r2.Next() {
				if n, err3 := db.ScanNode(r2); err3 == nil {
					updatedNodes = append(updatedNodes, n)
				}
			}
		}
	} else {
		updatedNodes = db.Get().ListAllNodes()
	}
	enriched := make([]map[string]any, 0, len(updatedNodes))
	for _, n := range updatedNodes {
		enriched = append(enriched, common.EnrichNodeMap(n, doneTS))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"code":      200,
		"server_ts": doneTS,
		"msg":       "节点联合深度测活完成（心跳 + 节点自检 + TCP/TLS REALITY 握手）",
		"data":      results,
		"nodes":     enriched,
	})
}

func (s *Server) handleAdminNodeForceResync(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	nodeID := strField(data, "node_id")
	_, _ = db.Get().DB().Exec(`UPDATE nodes SET pbk='', sid='', pending_key='FORCE_RESYNC',
		last_heartbeat='等待重新上报', last_heartbeat_ts=0, agent_health='', last_probe='' WHERE node_id = ?`, nodeID)
	db.Get().InvalidateNodesCache()
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": "重置指令已就绪！已开启重置接纳模式，节点将在下次回传时自动完成重绑并回传公钥。"})
}

func (s *Server) handleAdminNodeRevokeDelete(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	nodeID := strField(data, "node_id")
	_, _ = db.Get().DB().Exec("DELETE FROM nodes WHERE node_id = ?", nodeID)
	db.Get().InvalidateNodesCache()
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": "节点已被彻底从集群中吊销并移除！"})
}

func (s *Server) handleAdminNodeResetKey(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	nodeID := strField(data, "node_id")
	newKey := "nk_" + db.RandHex(20)
	_, _ = db.Get().DB().Exec("UPDATE nodes SET pending_key = ? WHERE node_id = ?", newKey, nodeID)
	writeJSON(w, http.StatusOK, map[string]any{
		"code":    200,
		"msg":     "重置密钥指令已就绪！节点将在 60 秒内心跳自动同步新密钥并持久化保存。",
		"new_key": newKey,
	})
}

func (s *Server) handleAdminUserEdit(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	target := strField(data, "target_user")
	limitMB := int64(intField(data, "limit_mb", 0))
	cleanExp := common.NormalizeExpireDate(strField(data, "expire_date"))
	isMonthly := 0
	if boolField(data, "is_monthly", false) {
		isMonthly = 1
	}
	resetDay := intField(data, "reset_day", 1)
	if resetDay <= 0 {
		resetDay = 1
	}
	userGroup := orDef(strField(data, "user_group"), "default")

	_, _ = db.Get().DB().Exec("UPDATE users SET traffic_limit_mb=?, expire_date=?, is_monthly=?, reset_day=?, user_group=? WHERE username=?",
		limitMB, cleanExp, isMonthly, resetDay, userGroup, target)
	db.Get().InvalidateUsersCache()
	writeJSON(w, http.StatusOK, map[string]any{
		"code":        200,
		"msg":         fmt.Sprintf("用户 [%s] 属性已更新！所属用户组：%s，到期时限：%s", target, userGroup, cleanExp),
		"expire_date": cleanExp,
		"user_group":  userGroup,
	})
}

func (s *Server) handleAdminUserResetUUID(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	target := strField(data, "target_user")
	newUUID := db.NewUUID()
	d := db.Get().DB()
	u, err := db.ScanUser(d.QueryRow("SELECT "+db.UserSelectCols+" FROM users WHERE username = ? LIMIT 1", target))
	if err == nil {
		_, _ = d.Exec("UPDATE users SET uuid = ? WHERE id = ?", newUUID, u.ID)
		db.Get().InvalidateUsersCache()
		title := "【安全通知】管理员已重置您的节点连接凭证 (UUID)"
		content := fmt.Sprintf("您好 %s，管理员已为您重置节点连接凭证。旧凭证已彻底失效断网，请登录控制台复制最新订阅地址重新导入！", target)
		go notify.NotifyUser(u, title, "<h3>"+html.EscapeString(title)+"</h3><p>"+html.EscapeString(content)+"</p>", content)
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": fmt.Sprintf("用户 [%s] 凭证 (UUID) 已重置为: %s", target, newUUID)})
}

func (s *Server) handleAdminUserResetPassword(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	target := strField(data, "target_user")
	newPwd := strField(data, "new_password")
	if len(newPwd) < 6 || len(newPwd) > 128 {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "新密码长度需在 6~128 位之间"})
		return
	}
	_, _ = db.Get().DB().Exec("UPDATE users SET password_hash = ? WHERE username = ?", db.HashPwd(newPwd), target)
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": fmt.Sprintf("用户 [%s] 密码已成功重置！", target)})
}

func (s *Server) handleAdminUserStatus(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	target := strField(data, "target_user")
	status := intField(data, "status", 1)
	_, _ = db.Get().DB().Exec("UPDATE users SET status = ? WHERE username = ?", status, target)
	db.Get().InvalidateUsersCache()
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": fmt.Sprintf("用户 [%s] 状态已更新", target)})
}

func (s *Server) handleAdminUserDelete(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	target := strField(data, "target_user")
	_, _ = db.Get().DB().Exec("DELETE FROM users WHERE username = ?", target)
	db.Get().InvalidateUsersCache()
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": fmt.Sprintf("用户 [%s] 已被彻底删除", target)})
}

func (s *Server) handleAdminNotifySend(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusForbidden, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	target := orDef(strField(data, "target"), "all")
	targetUser := strField(data, "target_user")
	title := strField(data, "title")
	content := strField(data, "content")
	if title == "" || content == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "通知标题和内容不能为空"})
		return
	}
	htmlBody := fmt.Sprintf("<div style='font-family:sans-serif;padding:15px;'><h3>%s</h3><p style='line-height:1.6;white-space:pre-wrap;'>%s</p></div>",
		html.EscapeString(title), html.EscapeString(content))

	d := db.Get().DB()
	if target == "single" {
		if targetUser == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"code": 400, "msg": "未指定接收用户"})
			return
		}
		u, err := db.ScanUser(d.QueryRow("SELECT "+db.UserSelectCols+" FROM users WHERE username = ? LIMIT 1", targetUser))
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"code": 404, "msg": fmt.Sprintf("用户 [%s] 不存在", targetUser)})
			return
		}
		ok, msg := notify.NotifyUser(u, title, htmlBody, content)
		if ok {
			writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": fmt.Sprintf("已成功向用户 [%s] 投递通知！通道：%s", targetUser, u.NotifyType)})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"code": 500, "msg": "投递失败: " + msg})
		return
	}

	var users []models.User
	if rows, err := d.Query("SELECT " + db.UserSelectCols + " FROM users WHERE status = 1 AND is_verified = 1 AND role = 'user'"); err == nil {
		defer rows.Close()
		for rows.Next() {
			if u, err2 := db.ScanUser(rows); err2 == nil {
				users = append(users, u)
			}
		}
	}
	if len(users) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": "全站暂无活跃用户，无需发送"})
		return
	}
	go func(list []models.User, t, h, c string) {
		for _, u := range list {
			notify.NotifyUser(u, t, h, c)
			time.Sleep(500 * time.Millisecond)
		}
	}(users, title, htmlBody, content)
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": fmt.Sprintf("已启动后台广播队列，正在按用户偏好向全站 %d 位用户逐一推送通知！", len(users))})
}
