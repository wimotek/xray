package server

import (
	"crypto/subtle"
	"fmt"
	"net/http"
	"strings"
	"time"

	"wimotek/hub-go/internal/common"
	"wimotek/hub-go/internal/config"
	"wimotek/hub-go/internal/db"
	"wimotek/hub-go/internal/security"
)

func (s *Server) handleAdminCardsGenerate(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	tGB := intField(data, "traffic_gb", 50)
	days := intField(data, "days", 30)
	count := intField(data, "count", 5)
	if count < 1 {
		count = 1
	} else if count > 500 {
		count = 500
	}
	isMonthly := 0
	if boolField(data, "is_monthly", false) {
		isMonthly = 1
	}
	d := db.Get().DB()
	tx, err := d.Begin()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"code": 500, "msg": err.Error()})
		return
	}
	created := make([]string, 0, count)
	for i := 0; i < count; i++ {
		code := "KM-" + strings.ToUpper(db.RandHex(6))
		if _, err := tx.Exec("INSERT INTO cards (code, traffic_gb, days, is_used, used_by, created_at, used_at, is_monthly) VALUES (?, ?, ?, 0, NULL, ?, '', ?)",
			code, tGB, days, now, isMonthly); err == nil {
			created = append(created, code)
		}
	}
	_ = tx.Commit()
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": "制卡成功", "cards": created})
}

func (s *Server) handleAdminCardsExport(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	sel := strSliceField(data, "selected_codes")
	startDate := strField(data, "start_date")
	endDate := strField(data, "end_date")

	d := db.Get().DB()
	var query string
	var args []any
	if len(sel) > 0 {
		ph := make([]string, len(sel))
		for i, c := range sel {
			ph[i] = "?"
			args = append(args, c)
		}
		query = "SELECT code FROM cards WHERE code IN (" + strings.Join(ph, ",") + ") ORDER BY created_at DESC"
	} else {
		conds := []string{"is_used = 0"}
		if startDate != "" {
			conds = append(conds, "SUBSTR(created_at,1,10) >= ?")
			args = append(args, startDate)
		}
		if endDate != "" {
			conds = append(conds, "SUBSTR(created_at,1,10) <= ?")
			args = append(args, endDate)
		}
		query = "SELECT code FROM cards WHERE " + strings.Join(conds, " AND ") + " ORDER BY created_at DESC"
	}
	var cards []string
	if rows, err := d.Query(query, args...); err == nil {
		defer rows.Close()
		for rows.Next() {
			var c string
			if rows.Scan(&c) == nil {
				cards = append(cards, c)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "count": len(cards), "text": strings.Join(cards, "\n")})
}

func (s *Server) handleAdminCardsDelete(w http.ResponseWriter, r *http.Request) {
	data := decodeJSON(r)
	if !common.CheckAdmin(r, strField(data, "admin_user"), strField(data, "admin_pwd")) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 403, "msg": "无权限"})
		return
	}
	mode := strField(data, "mode")
	d := db.Get().DB()
	var deleted int64
	switch mode {
	case "selected":
		sel := strSliceField(data, "selected_codes")
		if len(sel) == 0 {
			writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "请先勾选需要删除的卡密"})
			return
		}
		ph := make([]string, len(sel))
		args := make([]any, len(sel))
		for i, c := range sel {
			ph[i] = "?"
			args[i] = c
		}
		if res, err := d.Exec("DELETE FROM cards WHERE code IN ("+strings.Join(ph, ",")+")", args...); err == nil {
			deleted, _ = res.RowsAffected()
		}
	case "date":
		sd, ed := strField(data, "start_date"), strField(data, "end_date")
		if sd == "" && ed == "" {
			writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "请选择需要删除的日期范围"})
			return
		}
		conds := []string{"is_used = 0"}
		var args []any
		if sd != "" {
			conds = append(conds, "SUBSTR(created_at,1,10) >= ?")
			args = append(args, sd)
		}
		if ed != "" {
			conds = append(conds, "SUBSTR(created_at,1,10) <= ?")
			args = append(args, ed)
		}
		if res, err := d.Exec("DELETE FROM cards WHERE "+strings.Join(conds, " AND "), args...); err == nil {
			deleted, _ = res.RowsAffected()
		}
	case "invalid":
		if res, err := d.Exec("DELETE FROM cards WHERE is_used = 1"); err == nil {
			deleted, _ = res.RowsAffected()
		}
	default:
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "msg": "不支持的删除模式"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "msg": fmt.Sprintf("卡密清理完成！共成功删除 %d 张卡密。", deleted)})
}

func (s *Server) handleFakaGenerate(w http.ResponseWriter, r *http.Request) {
	if !strings.EqualFold(db.Get().GetSetting("faka_api_enable", "true"), "true") {
		writeJSON(w, http.StatusForbidden, map[string]any{"code": 403, "msg": "第三方发卡 API 接口已被管理员禁用"})
		return
	}
	data := map[string]any{}
	if r.Method == http.MethodPost {
		data = decodeJSON(r)
	}
	reqToken := strings.TrimSpace(r.Header.Get("Authorization"))
	if reqToken == "" {
		reqToken = strings.TrimSpace(r.URL.Query().Get("token"))
	}
	if reqToken == "" {
		reqToken = strField(data, "token")
	}
	reqToken = strings.TrimSpace(strings.TrimPrefix(reqToken, "Bearer "))

	ip := security.GetClientIP(r)
	validToken := strings.TrimSpace(db.Get().GetSetting("faka_api_token", config.Get().FakaAPIToken))
	if reqToken == "" || validToken == "" || subtle.ConstantTimeCompare([]byte(reqToken), []byte(validToken)) != 1 {
		if ok, _, _ := security.ConsumeRateLimit("faka_auth_fail", ip, 10, 300, true); !ok {
			writeRateLimit(w, "发卡 API 密钥错误次数过多，IP 已临时限流", 300, 0, 0)
			return
		}
		writeJSON(w, http.StatusForbidden, map[string]any{"code": 403, "msg": "Invalid API Token"})
		return
	}
	security.ResetRateCounter("faka_auth_fail", ip, true)

	tGB := intField(data, "gb", 100)
	if v := r.URL.Query().Get("gb"); v != "" {
		_, _ = fmt.Sscanf(v, "%d", &tGB)
	}
	days := intField(data, "days", 30)
	if v := r.URL.Query().Get("days"); v != "" {
		_, _ = fmt.Sscanf(v, "%d", &days)
	}
	isMonthly := 0
	if boolField(data, "is_monthly", false) {
		isMonthly = 1
	}
	if v := strings.ToLower(r.URL.Query().Get("is_monthly")); v == "1" || v == "true" {
		isMonthly = 1
	}
	code := "KM-" + strings.ToUpper(db.RandHex(6))
	now := time.Now().Format("2006-01-02 15:04:05")
	_, _ = db.Get().DB().Exec("INSERT INTO cards (code, traffic_gb, days, is_used, used_by, created_at, used_at, is_monthly) VALUES (?, ?, ?, 0, NULL, ?, '', ?)",
		code, tGB, days, now, isMonthly)
	if r.URL.Query().Get("format") == "json" {
		writeJSON(w, http.StatusOK, map[string]any{"code": 200, "card": code, "traffic_gb": tGB, "days": days, "is_monthly": isMonthly})
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(code))
}

func strSliceField(data map[string]any, key string) []string {
	raw, ok := data[key]
	if !ok || raw == nil {
		return nil
	}
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, it := range arr {
		if s := strings.TrimSpace(fmt.Sprint(it)); s != "" {
			out = append(out, s)
		}
	}
	return out
}
