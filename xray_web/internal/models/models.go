package models

type User struct {
	ID                int64   `json:"id"`
	Username          string  `json:"username"`
	PasswordHash      string  `json:"-"`
	UUID              string  `json:"uuid"`
	Email             string  `json:"email"`
	TrafficLimitMB    int64   `json:"traffic_limit_mb"`
	UsedMB            float64 `json:"used_mb"`
	ExpireDate        string  `json:"expire_date"`
	Role              string  `json:"role"`
	Status            int     `json:"status"`
	IsVerified        int     `json:"is_verified"`
	ServerChanKey     string  `json:"serverchan_key"`
	NotifyType        string  `json:"notify_type"`
	IsMonthly         int     `json:"is_monthly"`
	ResetDay          int     `json:"reset_day"`
	UserGroup         string  `json:"user_group"`
	ReferralCode      string  `json:"referral_code"`
	InvitedBy         string  `json:"invited_by"`
	ReferralCount     int     `json:"referral_count"`
	ReferralBonusGB   float64 `json:"referral_bonus_gb"`
	ReferralBonusDays int     `json:"referral_bonus_days"`
}

type Node struct {
	ID                   int64   `json:"id"`
	NodeID               string  `json:"node_id"`
	NodeKey              string  `json:"node_key"`
	PendingKey           string  `json:"pending_key"`
	Name                 string  `json:"name"`
	IP                   string  `json:"ip"`
	Port                 int     `json:"port"`
	Dest                 string  `json:"dest"`
	SNI                  string  `json:"sni"`
	ServerNames          string  `json:"server_names"`
	PBK                  string  `json:"pbk"`
	SID                  string  `json:"sid"`
	Status               int     `json:"status"`
	LastHeartbeat        string  `json:"last_heartbeat"`
	AllowAll             int     `json:"allow_all"`
	AllowedGroups        string  `json:"allowed_groups"`
	AllowedUsers         string  `json:"allowed_users"`
	IsApproved           int     `json:"is_approved"`
	NodePublicKey        string  `json:"node_public_key"`
	KeyLockStatus        string  `json:"key_lock_status"`
	LastChallengeNonce   string  `json:"last_challenge_nonce"`
	LastNonceCreatedAt   string  `json:"last_nonce_created_at"`
	NetMode              string  `json:"net_mode"`
	TunnelUUID           string  `json:"tunnel_uuid"`
	TunnelStatus         string  `json:"tunnel_status"`
	LastHeartbeatTS      float64 `json:"last_heartbeat_ts"`
	AgentHealth          string  `json:"agent_health"`
	LastProbe            string  `json:"last_probe"`
	CoreType             string  `json:"core_type"`
	Hy2Enabled           int     `json:"hy2_enabled"`
	Hy2Port              int     `json:"hy2_port"`
	Hy2SNI               string  `json:"hy2_sni"`
	Hy2Insecure          int     `json:"hy2_insecure"`
	Hy2CertSHA256        string  `json:"hy2_cert_sha256"`
	Hy2Mport             string  `json:"hy2_mport"`
	BlockCN              int     `json:"block_cn"`
	CNBlockApps          string  `json:"cn_block_apps"`
	CNBlockDomains       string  `json:"cn_block_domains"`
}

type Card struct {
	Code      string  `json:"code"`
	TrafficGB int     `json:"traffic_gb"`
	Days      int     `json:"days"`
	IsUsed    int     `json:"is_used"`
	UsedBy    *string `json:"used_by"`
	CreatedAt string  `json:"created_at"`
	UsedAt    string  `json:"used_at"`
	IsMonthly int     `json:"is_monthly"`
}

type AuditLog struct {
	ID        int64  `json:"id"`
	Level     string `json:"level"`
	EventType string `json:"event_type"`
	NodeID    string `json:"node_id"`
	NodeName  string `json:"node_name"`
	IP        string `json:"ip"`
	Message   string `json:"message"`
	CreatedAt string `json:"created_at"`
}

type UserAuditLog struct {
	ID        int64   `json:"id"`
	Username  string  `json:"username"`
	Category  string  `json:"category"` // login | traffic | recharge | security
	Action    string  `json:"action"`
	Level     string  `json:"level"` // info | success | warn | security
	IP        string  `json:"ip"`
	UserAgent string  `json:"user_agent"`
	NodeID    string  `json:"node_id"`
	NodeName  string  `json:"node_name"`
	AmountMB  float64 `json:"amount_mb"`
	CardCode  string  `json:"card_code"`
	Detail    string  `json:"detail"`
	CreatedAt string  `json:"created_at"`
}

type NotifyLog struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	WarnType string `json:"warn_type"`
	SentDate string `json:"sent_date"`
}

type SystemSetting struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}
