package backup

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"wimotek/hub-go/internal/config"
	"wimotek/hub-go/internal/db"
	"wimotek/hub-go/internal/models"
)

type Info struct {
	Filename  string  `json:"filename"`
	Format    string  `json:"format"`
	SizeBytes int64   `json:"size_bytes"`
	SizeHuman string  `json:"size_human"`
	CreatedAt string  `json:"created_at"`
	Timestamp float64 `json:"timestamp"`
	Tag       string  `json:"tag,omitempty"`
}

func Dir() string {
	return config.Get().BackupDir
}

func EnsureDir() {
	_ = os.MkdirAll(Dir(), 0o755)
}

func HumanSize(n int64) string {
	f := float64(n)
	for _, unit := range []string{"B", "KB", "MB", "GB"} {
		if f < 1024.0 {
			return fmt.Sprintf("%.1f %s", f, unit)
		}
		f /= 1024.0
	}
	return fmt.Sprintf("%.1f TB", f)
}

func IsValidFilename(name string) bool {
	if name == "" {
		return false
	}
	base := filepath.Base(name)
	if base != name || strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) {
		return false
	}
	return strings.HasPrefix(base, "xray_backup_") && (strings.HasSuffix(base, ".db") || strings.HasSuffix(base, ".json"))
}

// SafePath validates filename and confirms the resolved path stays strictly inside the backup directory.
func SafePath(filename string) (string, error) {
	if !IsValidFilename(filename) {
		return "", fmt.Errorf("非法备份文件名")
	}
	baseDir, err := filepath.Abs(Dir())
	if err != nil {
		return "", err
	}
	target, err := filepath.Abs(filepath.Join(baseDir, filename))
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(target, baseDir+string(os.PathSeparator)) {
		return "", fmt.Errorf("非法备份路径")
	}
	return target, nil
}

func sanitizeTag(raw string) string {
	var b strings.Builder
	for _, ch := range strings.TrimSpace(raw) {
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '-' {
			b.WriteRune(ch)
			if b.Len() >= 32 {
				break
			}
		}
	}
	if b.Len() == 0 {
		return "manual"
	}
	return b.String()
}

func List() []Info {
	EnsureDir()
	entries, err := os.ReadDir(Dir())
	if err != nil {
		return []Info{}
	}
	out := make([]Info, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !IsValidFilename(e.Name()) {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		f := "sqlite"
		if strings.HasSuffix(e.Name(), ".json") {
			f = "json"
		}
		out = append(out, Info{
			Filename:  e.Name(),
			Format:    f,
			SizeBytes: fi.Size(),
			SizeHuman: HumanSize(fi.Size()),
			CreatedAt: fi.ModTime().Format("2006-01-02 15:04:05"),
			Timestamp: float64(fi.ModTime().Unix()),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Timestamp > out[j].Timestamp })
	return out
}

func Prune(maxKeep int) int {
	if maxKeep <= 0 {
		maxKeep = 1
	}
	items := List()
	deleted := 0
	for i := maxKeep; i < len(items); i++ {
		if err := os.Remove(filepath.Join(Dir(), items[i].Filename)); err == nil {
			deleted++
		}
	}
	return deleted
}

func Create(tag string) (bool, string, Info) {
	EnsureDir()
	tag = sanitizeTag(tag)
	ts := time.Now().Format("20060102_150405")
	store := db.Get()
	if store.Dialect() == "mysql" {
		fname := fmt.Sprintf("xray_backup_%s_%s.json", ts, tag)
		dest := filepath.Join(Dir(), fname)
		if err := exportJSONSnapshot(dest); err != nil {
			_ = os.Remove(dest)
			return false, fmt.Sprintf("MySQL 逻辑备份异常: %v", err), Info{}
		}
		fi, err := os.Stat(dest)
		if err != nil {
			return false, err.Error(), Info{}
		}
		info := Info{
			Filename:  fname,
			Format:    "json",
			SizeBytes: fi.Size(),
			SizeHuman: HumanSize(fi.Size()),
			CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
			Timestamp: float64(fi.ModTime().Unix()),
			Tag:       tag,
		}
		return true, "逻辑热备份创建成功: " + fname, info
	}

	fname := fmt.Sprintf("xray_backup_%s_%s.db", ts, tag)
	dest := filepath.Join(Dir(), fname)
	d := store.DB()
	if d == nil {
		return false, "数据库尚未初始化", Info{}
	}
	safeDest := strings.ReplaceAll(dest, "'", "''")
	if _, err := d.Exec(fmt.Sprintf("VACUUM INTO '%s'", safeDest)); err != nil {
		_ = os.Remove(dest)
		return false, fmt.Sprintf("SQLite 热备份失败: %v", err), Info{}
	}
	_ = os.Chmod(dest, 0o600)
	fi, err := os.Stat(dest)
	if err != nil {
		return false, "备份完成但未找到目标文件", Info{}
	}
	info := Info{
		Filename:  fname,
		Format:    "sqlite",
		SizeBytes: fi.Size(),
		SizeHuman: HumanSize(fi.Size()),
		CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
		Timestamp: float64(fi.ModTime().Unix()),
		Tag:       tag,
	}
	return true, "备份创建成功: " + fname, info
}

func exportJSONSnapshot(dest string) error {
	store := db.Get()
	d := store.DB()
	if d == nil {
		return fmt.Errorf("db not initialized")
	}

	users := []map[string]any{}
	if rows, err := d.Query("SELECT " + db.UserSelectCols + " FROM users ORDER BY id ASC"); err == nil {
		defer rows.Close()
		for rows.Next() {
			if u, err := db.ScanUser(rows); err == nil {
				users = append(users, map[string]any{
					"id": u.ID, "username": u.Username, "password_hash": u.PasswordHash, "uuid": u.UUID,
					"email": u.Email, "traffic_limit_mb": u.TrafficLimitMB, "used_mb": u.UsedMB,
					"expire_date": u.ExpireDate, "role": u.Role, "status": u.Status, "is_verified": u.IsVerified,
					"serverchan_key": u.ServerChanKey, "notify_type": u.NotifyType, "is_monthly": u.IsMonthly,
					"reset_day": u.ResetDay, "user_group": u.UserGroup, "referral_code": u.ReferralCode,
					"invited_by": u.InvitedBy, "referral_count": u.ReferralCount,
					"referral_bonus_gb": u.ReferralBonusGB, "referral_bonus_days": u.ReferralBonusDays,
				})
			}
		}
	}
	nodes := store.ListAllNodes()
	cards := []models.Card{}
	if rows, err := d.Query("SELECT code, traffic_gb, days, is_used, used_by, COALESCE(created_at,''), COALESCE(used_at,''), COALESCE(is_monthly,0) FROM cards"); err == nil {
		defer rows.Close()
		for rows.Next() {
			var c models.Card
			if err := rows.Scan(&c.Code, &c.TrafficGB, &c.Days, &c.IsUsed, &c.UsedBy, &c.CreatedAt, &c.UsedAt, &c.IsMonthly); err == nil {
				cards = append(cards, c)
			}
		}
	}
	settings := []models.SystemSetting{}
	kCol := "key"
	if store.Dialect() == "mysql" {
		kCol = "`key`"
	}
	if rows, err := d.Query("SELECT " + kCol + ", COALESCE(value,'') FROM system_settings"); err == nil {
		defer rows.Close()
		for rows.Next() {
			var st models.SystemSetting
			if err := rows.Scan(&st.Key, &st.Value); err == nil {
				settings = append(settings, st)
			}
		}
	}
	payload := map[string]any{
		"version":     2,
		"dialect":     store.Dialect(),
		"exported_at": time.Now().Format("2006-01-02 15:04:05"),
		"tables": map[string]any{
			"users":           users,
			"nodes":           nodes,
			"cards":           cards,
			"system_settings": settings,
		},
	}
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(dest, b, 0o600)
}

func CheckSQLiteFile(path string) error {
	d, err := sql.Open("sqlite", fmt.Sprintf("file:%s?mode=ro", path))
	if err != nil {
		return err
	}
	defer d.Close()
	var res string
	if err := d.QueryRow("PRAGMA quick_check;").Scan(&res); err != nil {
		return err
	}
	if res != "ok" {
		return fmt.Errorf("quick_check=%s", res)
	}
	return nil
}

func Restore(filename string) (bool, string) {
	EnsureDir()
	src, err := SafePath(filename)
	if err != nil {
		return false, "非法备份文件名"
	}
	if _, err := os.Stat(src); err != nil {
		return false, "备份快照不存在: " + filename
	}
	if strings.HasSuffix(filename, ".json") {
		return restoreJSONSnapshot(src)
	}
	store := db.Get()
	if store.Dialect() != "sqlite" {
		return false, "当前运行在 MySQL 模式下，请上传或选择 .json 逻辑快照文件进行恢复"
	}
	if err := CheckSQLiteFile(src); err != nil {
		return false, fmt.Sprintf("备份快照损坏，未通过完整性检查: %v", err)
	}
	dbPath := config.Get().EffectiveDBPath()
	safety := dbPath + ".pre_restore_safety_bak"
	_ = copyFile(dbPath, safety)
	_ = store.ResetEngine()
	if err := copyFile(src, dbPath); err != nil {
		_ = copyFile(safety, dbPath)
		_ = store.InitDB(true)
		return false, fmt.Sprintf("还原数据库失败: %v", err)
	}
	_ = os.Remove(dbPath + "-wal")
	_ = os.Remove(dbPath + "-shm")
	if err := store.InitDB(true); err != nil {
		_ = copyFile(safety, dbPath)
		_ = store.InitDB(true)
		return false, fmt.Sprintf("恢复后重新打开失败，已回滚: %v", err)
	}
	return true, "数据库已成功安全恢复至快照: " + filename
}

func restoreJSONSnapshot(src string) (bool, string) {
	b, err := os.ReadFile(src)
	if err != nil {
		return false, fmt.Sprintf("读取快照失败: %v", err)
	}
	var payload struct {
		Tables struct {
			Users          []map[string]any `json:"users"`
			Nodes          []models.Node    `json:"nodes"`
			Cards          []models.Card    `json:"cards"`
			SystemSettings []models.SystemSetting `json:"system_settings"`
		} `json:"tables"`
	}
	if err := json.Unmarshal(b, &payload); err != nil {
		return false, fmt.Sprintf("JSON 快照解析失败: %v", err)
	}
	if len(payload.Tables.Users) == 0 && len(payload.Tables.Nodes) == 0 {
		return false, "JSON 快照缺少核心业务表数据"
	}
	store := db.Get()
	d := store.DB()
	if d == nil {
		return false, "数据库未初始化"
	}
	tx, err := d.Begin()
	if err != nil {
		return false, err.Error()
	}
	rollback := func(err error) (bool, string) {
		_ = tx.Rollback()
		return false, fmt.Sprintf("恢复逻辑快照失败（事务已回滚）: %v", err)
	}
	for _, tbl := range []string{"users", "nodes", "cards", "system_settings"} {
		if _, err := tx.Exec("DELETE FROM " + tbl); err != nil {
			return rollback(err)
		}
	}
	strOf := func(m map[string]any, k string) string {
		if v, ok := m[k]; ok && v != nil {
			return fmt.Sprint(v)
		}
		return ""
	}
	numOf := func(m map[string]any, k string) float64 {
		if v, ok := m[k].(float64); ok {
			return v
		}
		return 0
	}
	for _, u := range payload.Tables.Users {
		_, err := tx.Exec(`INSERT INTO users (username,password_hash,uuid,email,traffic_limit_mb,used_mb,expire_date,role,status,is_verified,serverchan_key,notify_type,is_monthly,reset_day,user_group,referral_code,invited_by,referral_count,referral_bonus_gb,referral_bonus_days)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			strOf(u, "username"), strOf(u, "password_hash"), strOf(u, "uuid"), strOf(u, "email"),
			int64(numOf(u, "traffic_limit_mb")), numOf(u, "used_mb"), strOf(u, "expire_date"), strOf(u, "role"),
			int(numOf(u, "status")), int(numOf(u, "is_verified")), strOf(u, "serverchan_key"), strOf(u, "notify_type"),
			int(numOf(u, "is_monthly")), int(numOf(u, "reset_day")), strOf(u, "user_group"),
			strOf(u, "referral_code"), strOf(u, "invited_by"), int(numOf(u, "referral_count")),
			numOf(u, "referral_bonus_gb"), int(numOf(u, "referral_bonus_days")),
		)
		if err != nil {
			return rollback(err)
		}
	}
	for _, n := range payload.Tables.Nodes {
		_, err := tx.Exec(`INSERT INTO nodes (node_id,node_key,pending_key,name,ip,port,dest,sni,server_names,pbk,sid,status,last_heartbeat,allow_all,allowed_groups,allowed_users,is_approved,node_public_key,key_lock_status,last_challenge_nonce,last_nonce_created_at,net_mode,tunnel_uuid,tunnel_status,last_heartbeat_ts,agent_health,last_probe,core_type,hy2_enabled,hy2_port,hy2_sni,hy2_insecure,hy2_cert_sha256,hy2_mport,block_cn,cn_block_apps,cn_block_domains)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			n.NodeID, n.NodeKey, n.PendingKey, n.Name, n.IP, n.Port, n.Dest, n.SNI, n.ServerNames, n.PBK, n.SID,
			n.Status, n.LastHeartbeat, n.AllowAll, n.AllowedGroups, n.AllowedUsers, n.IsApproved,
			n.NodePublicKey, n.KeyLockStatus, n.LastChallengeNonce, n.LastNonceCreatedAt, n.NetMode,
			n.TunnelUUID, n.TunnelStatus, n.LastHeartbeatTS, n.AgentHealth, n.LastProbe,
			n.CoreType, n.Hy2Enabled, n.Hy2Port, n.Hy2SNI, n.Hy2Insecure, n.Hy2CertSHA256, n.Hy2Mport, n.BlockCN,
			n.CNBlockApps, n.CNBlockDomains,
		)
		if err != nil {
			return rollback(err)
		}
	}
	for _, c := range payload.Tables.Cards {
		_, err := tx.Exec(`INSERT INTO cards (code,traffic_gb,days,is_used,used_by,created_at,used_at,is_monthly) VALUES (?,?,?,?,?,?,?,?)`,
			c.Code, c.TrafficGB, c.Days, c.IsUsed, c.UsedBy, c.CreatedAt, c.UsedAt, c.IsMonthly)
		if err != nil {
			return rollback(err)
		}
	}
	for _, st := range payload.Tables.SystemSettings {
		if err := db.UpsertSettingTx(tx, store.Dialect(), st.Key, st.Value); err != nil {
			return rollback(err)
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err.Error()
	}
	return true, "逻辑快照已成功恢复: " + filepath.Base(src)
}

func Delete(filename string) (bool, string) {
	target, err := SafePath(filename)
	if err != nil {
		return false, "非法备份文件名"
	}
	if _, err := os.Stat(target); err != nil {
		return false, "目标备份文件不存在"
	}
	if err := os.Remove(target); err != nil {
		return false, fmt.Sprintf("删除备份文件失败: %v", err)
	}
	return true, "备份文件已成功删除"
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}
