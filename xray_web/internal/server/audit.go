package server

import (
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"wimotek/hub-go/internal/common"
	"wimotek/hub-go/internal/db"
	"wimotek/hub-go/internal/models"
)

func sanitizeUA(r *http.Request) string {
	ua := strings.TrimSpace(r.Header.Get("User-Agent"))
	if len(ua) > 180 {
		return ua[:180]
	}
	return ua
}

// handleUserAuditCenter returns strictly user-isolated audit logs (login, traffic, recharge, security).
// Horizontal privilege escalation (requesting another user's records) and vertical escalation
// (requesting cluster-level logs) are explicitly blocked with HTTP 403.
func (s *Server) handleUserAuditCenter(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	username := strField(data, "username")
	authUser, status, errMsg := verifyUserAuth(r, data, username)
	if status != http.StatusOK {
		writeJSON(w, status, map[string]any{"code": status, "msg": errMsg})
		return
	}

	// Hard permission isolation guard against horizontal/vertical escalation
	reqTarget := strField(data, "target_username")
	if reqTarget != "" && !strings.EqualFold(reqTarget, authUser.Username) {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"code": 403,
			"msg":  "权限隔离拦截：普通用户仅允许查看本人账号的审计记录",
		})
		return
	}
	category := strings.ToLower(strField(data, "category"))
	if category == "cluster" {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"code": 403,
			"msg":  "权限隔离拦截：集群级系统审计仅限管理员访问",
		})
		return
	}
	if category != "login" && category != "traffic" && category != "recharge" && category != "security" {
		category = "all"
	}

	levelFilter := strings.ToLower(strField(data, "level"))
	keyword := strings.ToLower(strField(data, "keyword"))
	days := intField(data, "days", 0)
	limit := intField(data, "limit", 200)
	if limit <= 0 || limit > 500 {
		limit = 200
	}

	d := db.Get().DB()
	if d == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"code": 503, "msg": "数据库服务暂不可用"})
		return
	}

	cutoff := ""
	if days > 0 && days <= 365 {
		cutoff = time.Now().AddDate(0, 0, -days).Format("2006-01-02 15:04:05")
	}

	// Query strictly bound to authUser.Username
	var records []models.UserAuditLog
	q := `SELECT id, username, category, COALESCE(action,''), COALESCE(level,'info'),
		COALESCE(ip,''), COALESCE(user_agent,''), COALESCE(node_id,''), COALESCE(node_name,''),
		COALESCE(amount_mb,0), COALESCE(card_code,''), COALESCE(detail,''), COALESCE(created_at,'')
		FROM user_audit_logs WHERE username = ?`
	args := []any{authUser.Username}
	if cutoff != "" {
		q += " AND created_at >= ?"
		args = append(args, cutoff)
	}
	q += " ORDER BY id DESC LIMIT ?"
	args = append(args, limit)

	seenRechargeCards := map[string]bool{}
	if rows, err := d.Query(q, args...); err == nil {
		defer rows.Close()
		for rows.Next() {
			var rec models.UserAuditLog
			if rows.Scan(&rec.ID, &rec.Username, &rec.Category, &rec.Action, &rec.Level,
				&rec.IP, &rec.UserAgent, &rec.NodeID, &rec.NodeName,
				&rec.AmountMB, &rec.CardCode, &rec.Detail, &rec.CreatedAt) == nil {
				if rec.Category == "recharge" && rec.CardCode != "" {
					seenRechargeCards[rec.CardCode] = true
				}
				records = append(records, rec)
			}
		}
	}

	// Merge historical redeemed cards belonging strictly to authUser.Username
	cardQ := "SELECT code, traffic_gb, days, COALESCE(used_at,''), COALESCE(is_monthly,0) FROM cards WHERE is_used = 1 AND used_by = ?"
	cardArgs := []any{authUser.Username}
	if cutoff != "" {
		cardQ += " AND used_at >= ?"
		cardArgs = append(cardArgs, cutoff)
	}
	cardQ += " ORDER BY used_at DESC LIMIT 100"
	if crows, err := d.Query(cardQ, cardArgs...); err == nil {
		defer crows.Close()
		var synthID int64 = -1
		for crows.Next() {
			var code, usedAt string
			var gb, cdays, isMonthly int
			if crows.Scan(&code, &gb, &cdays, &usedAt, &isMonthly) == nil {
				if seenRechargeCards[code] {
					continue
				}
				quotaDesc := fmt.Sprintf("+%d GB", gb)
				if gb == 0 {
					quotaDesc = "不限流量"
				}
				daysDesc := fmt.Sprintf("+%d 天", cdays)
				if cdays >= 3650 {
					daysDesc = "永久有效"
				}
				modeDesc := "固定流量包"
				if isMonthly == 1 {
					modeDesc = "月度周期重置"
				}
				records = append(records, models.UserAuditLog{
					ID:        synthID,
					Username:  authUser.Username,
					Category:  "recharge",
					Action:    "CARD_REDEEMED",
					Level:     "success",
					CardCode:  code,
					AmountMB:  float64(gb) * 1024,
					Detail:    fmt.Sprintf("历史核销卡密 %s（%s / %s · %s）", code, quotaDesc, daysDesc, modeDesc),
					CreatedAt: usedAt,
				})
				synthID--
			}
		}
	}

	sort.SliceStable(records, func(i, j int) bool {
		return records[i].CreatedAt > records[j].CreatedAt
	})

	// Summary stats across the user's isolated scope (before category tab filtering)
	summary := map[string]any{
		"total":            len(records),
		"login_count":      0,
		"failed_login":     0,
		"traffic_count":    0,
		"traffic_total_mb": 0.0,
		"recharge_count":   0,
		"security_count":   0,
	}
	loginCnt, failedCnt, trafficCnt, rechargeCnt, secCnt := 0, 0, 0, 0, 0
	trafficTotalMB := 0.0

	filtered := make([]models.UserAuditLog, 0, len(records))
	for _, rec := range records {
		switch rec.Category {
		case "login":
			loginCnt++
			if rec.Level == "warn" || rec.Level == "security" {
				failedCnt++
			}
		case "traffic":
			trafficCnt++
			trafficTotalMB += rec.AmountMB
		case "recharge":
			rechargeCnt++
		case "security":
			secCnt++
		}

		if category != "all" && rec.Category != category {
			continue
		}
		if levelFilter != "" && levelFilter != "all" && !strings.EqualFold(rec.Level, levelFilter) {
			continue
		}
		if keyword != "" {
			hay := strings.ToLower(rec.Action + " " + rec.IP + " " + rec.UserAgent + " " + rec.NodeName + " " + rec.CardCode + " " + rec.Detail)
			if !strings.Contains(hay, keyword) {
				continue
			}
		}
		filtered = append(filtered, rec)
	}
	summary["login_count"] = loginCnt
	summary["failed_login"] = failedCnt
	summary["traffic_count"] = trafficCnt
	summary["traffic_total_mb"] = math.Round(trafficTotalMB*100) / 100
	summary["recharge_count"] = rechargeCnt
	summary["security_count"] = secCnt

	writeJSON(w, http.StatusOK, map[string]any{
		"code":            200,
		"isolation_scope": "self_only",
		"username":        authUser.Username,
		"summary":         summary,
		"records":         filtered,
	})
}

// handleAdminAuditList provides full cross-user and cluster audit visibility for administrators.
func (s *Server) handleAdminAuditList(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusForbidden, map[string]any{"code": 403, "msg": "无权限"})
		return
	}

	targetUser := strField(data, "target_username")
	category := strings.ToLower(strField(data, "category"))
	if category == "" {
		category = "all"
	}
	levelFilter := strings.ToLower(strField(data, "level"))
	keyword := strings.ToLower(strField(data, "keyword"))
	days := intField(data, "days", 0)
	limit := intField(data, "limit", 300)
	if limit <= 0 || limit > 1000 {
		limit = 300
	}

	d := db.Get().DB()
	if d == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"code": 503, "msg": "数据库服务暂不可用"})
		return
	}

	cutoff := ""
	if days > 0 && days <= 365 {
		cutoff = time.Now().AddDate(0, 0, -days).Format("2006-01-02 15:04:05")
	}

	type unifiedRecord struct {
		ID        int64   `json:"id"`
		Scope     string  `json:"scope"`
		Username  string  `json:"username"`
		Category  string  `json:"category"`
		Action    string  `json:"action"`
		Level     string  `json:"level"`
		IP        string  `json:"ip"`
		UserAgent string  `json:"user_agent"`
		NodeID    string  `json:"node_id"`
		NodeName  string  `json:"node_name"`
		AmountMB  float64 `json:"amount_mb"`
		CardCode  string  `json:"card_code"`
		Detail    string  `json:"detail"`
		CreatedAt string  `json:"created_at"`
	}

	all := make([]unifiedRecord, 0, limit)

	// 1. User-level audit logs
	if !strings.EqualFold(targetUser, "system") {
		uq := `SELECT id, username, category, COALESCE(action,''), COALESCE(level,'info'),
			COALESCE(ip,''), COALESCE(user_agent,''), COALESCE(node_id,''), COALESCE(node_name,''),
			COALESCE(amount_mb,0), COALESCE(card_code,''), COALESCE(detail,''), COALESCE(created_at,'')
			FROM user_audit_logs WHERE 1=1`
		var uargs []any
		if targetUser != "" && !strings.EqualFold(targetUser, "all") {
			uq += " AND username = ?"
			uargs = append(uargs, targetUser)
		}
		if cutoff != "" {
			uq += " AND created_at >= ?"
			uargs = append(uargs, cutoff)
		}
		uq += " ORDER BY id DESC LIMIT ?"
		uargs = append(uargs, limit)
		if rows, err := d.Query(uq, uargs...); err == nil {
			defer rows.Close()
			for rows.Next() {
				var r unifiedRecord
				r.Scope = "user"
				if rows.Scan(&r.ID, &r.Username, &r.Category, &r.Action, &r.Level,
					&r.IP, &r.UserAgent, &r.NodeID, &r.NodeName,
					&r.AmountMB, &r.CardCode, &r.Detail, &r.CreatedAt) == nil {
					all = append(all, r)
				}
			}
		}
	}

	// 2. Cluster-level audit logs
	if targetUser == "" || strings.EqualFold(targetUser, "all") || strings.EqualFold(targetUser, "system") {
		cq := `SELECT id, COALESCE(level,'info'), COALESCE(event_type,''), COALESCE(node_id,''),
			COALESCE(node_name,''), COALESCE(ip,''), COALESCE(message,''), COALESCE(created_at,'')
			FROM audit_logs WHERE 1=1`
		var cargs []any
		if cutoff != "" {
			cq += " AND created_at >= ?"
			cargs = append(cargs, cutoff)
		}
		cq += " ORDER BY id DESC LIMIT ?"
		cargs = append(cargs, limit)
		if rows, err := d.Query(cq, cargs...); err == nil {
			defer rows.Close()
			for rows.Next() {
				var r unifiedRecord
				r.Scope = "cluster"
				r.Username = "system"
				r.Category = "cluster"
				if rows.Scan(&r.ID, &r.Level, &r.Action, &r.NodeID, &r.NodeName, &r.IP, &r.Detail, &r.CreatedAt) == nil {
					all = append(all, r)
				}
			}
		}
	}

	sort.SliceStable(all, func(i, j int) bool {
		return all[i].CreatedAt > all[j].CreatedAt
	})

	loginCnt, failedCnt, trafficCnt, rechargeCnt, secCnt, clusterCnt, alertCnt := 0, 0, 0, 0, 0, 0, 0
	trafficTotalMB := 0.0
	filtered := make([]unifiedRecord, 0, len(all))
	for _, item := range all {
		if item.Level == "warn" || item.Level == "security" {
			alertCnt++
		}
		switch item.Category {
		case "login":
			loginCnt++
			if item.Level == "warn" || item.Level == "security" {
				failedCnt++
			}
		case "traffic":
			trafficCnt++
			trafficTotalMB += item.AmountMB
		case "recharge":
			rechargeCnt++
		case "security":
			secCnt++
		case "cluster":
			clusterCnt++
		}

		if category != "all" && item.Category != category {
			continue
		}
		if levelFilter != "" && levelFilter != "all" && !strings.EqualFold(item.Level, levelFilter) {
			continue
		}
		if keyword != "" {
			hay := strings.ToLower(item.Username + " " + item.Action + " " + item.IP + " " + item.NodeName + " " + item.CardCode + " " + item.Detail)
			if !strings.Contains(hay, keyword) {
				continue
			}
		}
		filtered = append(filtered, item)
	}

	if len(filtered) > limit {
		filtered = filtered[:limit]
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"code":            200,
		"isolation_scope": "global_admin",
		"summary": map[string]any{
			"total":            len(all),
			"alert_count":      alertCnt,
			"login_count":      loginCnt,
			"failed_login":     failedCnt,
			"traffic_count":    trafficCnt,
			"traffic_total_mb": math.Round(trafficTotalMB*100) / 100,
			"recharge_count":   rechargeCnt,
			"security_count":   secCnt,
			"cluster_count":    clusterCnt,
		},
		"records": filtered,
	})
}

func (s *Server) handleAdminAuditClear(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusForbidden, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	scope := strings.ToLower(strField(data, "scope"))
	d := db.Get().DB()
	if d == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"code": 503, "msg": "数据库服务暂不可用"})
		return
	}
	switch scope {
	case "user":
		_, _ = d.Exec("DELETE FROM user_audit_logs")
	case "all":
		_, _ = d.Exec("DELETE FROM audit_logs")
		_, _ = d.Exec("DELETE FROM user_audit_logs")
	default:
		_, _ = d.Exec("DELETE FROM audit_logs")
	}
	auditCacheMu.Lock()
	auditCache = nil
	auditCacheExp = time.Time{}
	auditCacheMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": "审计日志清理完成"})
}
