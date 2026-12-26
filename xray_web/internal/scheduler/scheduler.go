package scheduler

import (
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"wimotek/hub-go/internal/backup"
	"wimotek/hub-go/internal/cache"
	"wimotek/hub-go/internal/db"
	"wimotek/hub-go/internal/models"
	"wimotek/hub-go/internal/notify"
)

func RunScheduledCheck(force bool) (int, int, string) {
	store := db.Get()
	if !strings.EqualFold(store.GetSetting("task_notify_enable", "true"), "true") && !force {
		return 0, 0, "定时任务未开启"
	}
	trafficThreshold, _ := strconv.Atoi(store.GetSetting("task_traffic_threshold", "80"))
	if trafficThreshold <= 0 {
		trafficThreshold = 80
	}
	expireDays, _ := strconv.Atoi(store.GetSetting("task_expire_days", "3"))
	if expireDays <= 0 {
		expireDays = 3
	}

	d := store.DB()
	if d == nil {
		return 0, 0, "数据库未就绪"
	}
	today := time.Now()
	curYM := today.Format("2006-01")
	curDay := today.Day()
	nowStr := today.Format("2006-01-02 15:04:05")

	existingLogs := map[string]bool{}
	if !force {
		if rows, err := d.Query("SELECT username, warn_type FROM notify_logs"); err == nil {
			defer rows.Close()
			for rows.Next() {
				var un, wt string
				if rows.Scan(&un, &wt) == nil {
					existingLogs[un+"\x00"+wt] = true
				}
			}
		}
	}

	var users []models.User
	if rows, err := d.Query("SELECT " + db.UserSelectCols + " FROM users WHERE status = 1 AND is_verified = 1 AND role = 'user'"); err == nil {
		defer rows.Close()
		for rows.Next() {
			if u, err := db.ScanUser(rows); err == nil {
				users = append(users, u)
			}
		}
	}

	didReset := false
	trafficSent := 0
	expireSent := 0

	for _, u := range users {
		if u.IsMonthly == 1 {
			rd := u.ResetDay
			if rd <= 0 {
				rd = 1
			}
			key := "monthly_reset_" + curYM
			if (curDay >= rd || force) && (force || !existingLogs[u.Username+"\x00"+key]) {
				_, _ = d.Exec("UPDATE users SET used_mb = 0 WHERE id = ?", u.ID)
				_, _ = d.Exec("INSERT INTO notify_logs (username, warn_type, sent_date) VALUES (?, ?, ?)", u.Username, key, nowStr)
				u.UsedMB = 0
				didReset = true
				title := "【流量已重置】您的每月固定流量套餐已刷新"
				msg := fmt.Sprintf("您好 %s，今天是您的每月固定套餐重置日（每月 %d 号），已用流量已恢复满格！", u.Username, rd)
				notify.NotifyUser(u, title, "<h3>"+title+"</h3><p>"+msg+"</p>", msg)
			}
		}
		if u.TrafficLimitMB > 0 {
			pct := (u.UsedMB / float64(u.TrafficLimitMB)) * 100.0
			if pct >= 100.0 {
				ek := fmt.Sprintf("traffic_exhausted_%d", u.TrafficLimitMB)
				if u.IsMonthly == 1 {
					ek = fmt.Sprintf("traffic_exhausted_%s_%d", curYM, u.TrafficLimitMB)
				}
				if force || !existingLogs[u.Username+"\x00"+ek] {
					title := "【流量已用尽】您的节点服务已自动暂停"
					msg := fmt.Sprintf("您好 %s，当前已用流量 %.1fMB 已达到配额上限 %dMB，节点接入与订阅已自动暂停。充值或联系管理员增加流量后将自动恢复。", u.Username, u.UsedMB, u.TrafficLimitMB)
					if ok, _ := notify.NotifyUser(u, title, "<h3>"+title+"</h3><p>"+msg+"</p>", msg); ok {
						trafficSent++
						_, _ = d.Exec("INSERT INTO notify_logs (username, warn_type, sent_date) VALUES (?, ?, ?)", u.Username, ek, nowStr)
					}
				}
			} else if pct >= float64(trafficThreshold) {
				wk := fmt.Sprintf("traffic_warn_%d", u.TrafficLimitMB)
				if u.IsMonthly == 1 {
					wk = fmt.Sprintf("traffic_warn_%s_%d", curYM, u.TrafficLimitMB)
				}
				if force || !existingLogs[u.Username+"\x00"+wk] {
					title := "【流量预警】您的节点可用流量已不足"
					msg := fmt.Sprintf("您好 %s，当前已用流量已达 %.1fMB / %dMB (%.1f%%)。请及时充值续费。", u.Username, u.UsedMB, u.TrafficLimitMB, pct)
					if ok, _ := notify.NotifyUser(u, title, "<h3>"+title+"</h3><p>"+msg+"</p>", msg); ok {
						trafficSent++
						_, _ = d.Exec("INSERT INTO notify_logs (username, warn_type, sent_date) VALUES (?, ?, ?)", u.Username, wk, nowStr)
					}
				}
			}
		}
		exp := strings.TrimSpace(u.ExpireDate)
		if len(exp) >= 10 && !strings.HasPrefix(exp, "2099") {
			if expDate, err := time.ParseInLocation("2006-01-02", exp[:10], time.Local); err == nil {
				daysLeft := int(time.Until(expDate).Hours() / 24)
				if daysLeft >= 0 && daysLeft <= expireDays {
					wk := fmt.Sprintf("expire_warn_%s_days_%d", exp[:10], daysLeft)
					if force || !existingLogs[u.Username+"\x00"+wk] {
						title := "【到期提醒】您的节点套餐即将到期"
						msg := fmt.Sprintf("您好 %s，您的节点服务套餐将于 %s 到期 (仅剩 %d 天)。到期后服务将自动暂停。", u.Username, exp, daysLeft)
						if ok, _ := notify.NotifyUser(u, title, "<h3>"+title+"</h3><p>"+msg+"</p>", msg); ok {
							expireSent++
							_, _ = d.Exec("INSERT INTO notify_logs (username, warn_type, sent_date) VALUES (?, ?, ?)", u.Username, wk, nowStr)
						}
					}
				}
			}
		}
	}

	if didReset {
		store.InvalidateUsersCache()
	}
	checkPendingNodesTimeout(force)
	store.SetSetting("task_last_run", time.Now().Format("2006-01-02 15:04:05"))
	return trafficSent, expireSent, fmt.Sprintf("检测完毕，已推送 %d 条流量预警，%d 条到期预警", trafficSent, expireSent)
}

func checkPendingNodesTimeout(force bool) {
	store := db.Get()
	if !strings.EqualFold(store.GetSetting("pending_node_notify_enable", "true"), "true") && !force {
		return
	}
	timeoutMin, _ := strconv.Atoi(store.GetSetting("pending_node_timeout_min", "10"))
	if timeoutMin <= 0 {
		timeoutMin = 10
	}
	d := store.DB()
	if d == nil {
		return
	}
	rows, err := d.Query("SELECT " + db.NodeSelectCols + " FROM nodes WHERE is_approved = 0")
	if err != nil {
		return
	}
	defer rows.Close()
	now := time.Now()
	nowStr := now.Format("2006-01-02 15:04:05")
	for rows.Next() {
		n, err := db.ScanNode(rows)
		if err != nil || n.LastHeartbeat == "" {
			continue
		}
		hbTime, err := time.ParseInLocation("2006-01-02 15:04:05", n.LastHeartbeat, time.Local)
		if err != nil {
			continue
		}
		waitMin := int(now.Sub(hbTime).Minutes())
		if waitMin < timeoutMin && !force {
			continue
		}
		wk := "pending_timeout_" + n.NodeID
		var cnt int
		_ = d.QueryRow("SELECT COUNT(*) FROM notify_logs WHERE username = 'ADMIN' AND warn_type = ?", wk).Scan(&cnt)
		if cnt > 0 && !force {
			continue
		}
		title := fmt.Sprintf("⚠️【待审批节点超时告警】节点 %s 滞留隔离区超 %d 分钟！", n.Name, waitMin)
		text := fmt.Sprintf("节点: %s\nID: %s\n来源: %s:%d\n滞留: %d分钟", n.Name, n.NodeID, n.IP, n.Port, waitMin)
		if ok, m := notify.NotifyAdmin(title, "<h3>"+title+"</h3><pre>"+text+"</pre>", text); ok {
			_, _ = d.Exec("INSERT INTO notify_logs (username, warn_type, sent_date) VALUES ('ADMIN', ?, ?)", wk, nowStr)
			store.AddAuditLog("warn", "PENDING_NODE_TIMEOUT_ALERT", n.NodeID, n.Name, n.IP, fmt.Sprintf("待审批节点滞留超限 (%dm): %s", waitMin, m))
		}
	}
}

func checkAutoBackup() {
	store := db.Get()
	if !strings.EqualFold(store.GetSetting("auto_backup_enabled", "true"), "true") {
		return
	}
	intervalHours, _ := strconv.Atoi(store.GetSetting("backup_interval_hours", "24"))
	if intervalHours <= 0 {
		intervalHours = 24
	}
	maxCount, _ := strconv.Atoi(store.GetSetting("backup_max_count", "7"))
	if maxCount <= 0 {
		maxCount = 7
	}
	lastStr := strings.TrimSpace(store.GetSetting("last_backup_time", ""))
	need := lastStr == ""
	if !need {
		if lastDT, err := time.ParseInLocation("2006-01-02 15:04:05", lastStr, time.Local); err != nil || time.Since(lastDT) >= time.Duration(intervalHours)*time.Hour {
			need = true
		}
	}
	if !need {
		return
	}
	ok, msg, info := backup.Create("auto")
	if ok {
		store.SetSetting("last_backup_time", time.Now().Format("2006-01-02 15:04:05"))
		pruned := backup.Prune(maxCount)
		log.Printf("[Scheduler Backup] 自动备份成功: %s (%s), 清理 %d 份旧备份", info.Filename, info.SizeHuman, pruned)
	} else {
		log.Printf("[Scheduler Backup] 自动备份未成功: %s", msg)
	}
}

func pruneHistoricalLogs() {
	d := db.Get().DB()
	if d == nil {
		return
	}
	// Keep the latest 5,000 audit_logs entries and prune notify_logs older than 180 days.
	var cutoffID int64
	if err := d.QueryRow("SELECT id FROM audit_logs ORDER BY id DESC LIMIT 1 OFFSET 5000").Scan(&cutoffID); err == nil && cutoffID > 0 {
		if res, err2 := d.Exec("DELETE FROM audit_logs WHERE id <= ?", cutoffID); err2 == nil {
			if n, _ := res.RowsAffected(); n > 0 {
				log.Printf("[Scheduler] 已自动归档清理 %d 条历史审计日志", n)
			}
		}
	}
	cutoffDate := time.Now().AddDate(0, 0, -180).Format("2006-01-02 15:04:05")
	_, _ = d.Exec("DELETE FROM notify_logs WHERE sent_date != '' AND sent_date < ?", cutoffDate)
}

func Start(stop <-chan struct{}) {
	go func() {
		select {
		case <-time.After(10 * time.Second):
		case <-stop:
			return
		}
		ticker := time.NewTicker(15 * time.Minute)
		defer ticker.Stop()
		for {
			RunScheduledCheck(false)
			checkAutoBackup()
			cache.Get().CleanupExpiredSQL()
			pruneHistoricalLogs()
			select {
			case <-ticker.C:
			case <-stop:
				return
			}
		}
	}()
}
