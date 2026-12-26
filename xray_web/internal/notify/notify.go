package notify

import (
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"time"

	"wimotek/hub-go/internal/db"
	"wimotek/hub-go/internal/models"
)

var serverChanHTTPClient = &http.Client{
	Timeout: 10 * time.Second,
	Transport: &http.Transport{
		MaxIdleConns:        20,
		MaxIdleConnsPerHost: 10,
		IdleConnTimeout:     60 * time.Second,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
	},
}

func hasHeaderControlChars(s string) bool {
	return strings.ContainsAny(s, "\r\n\x00")
}

func sanitizeSingleLine(s string) string {
	return strings.NewReplacer("\r", "", "\n", "", "\x00", "").Replace(strings.TrimSpace(s))
}

func encodeHeaderUTF8(s string) string {
	return "=?UTF-8?B?" + base64.StdEncoding.EncodeToString([]byte(sanitizeSingleLine(s))) + "?="
}

func SendSMTPEmail(toEmail, subject, htmlBody string) (bool, string) {
	store := db.Get()
	host := strings.TrimSpace(store.GetSetting("smtp_host", ""))
	port, err := strconv.Atoi(strings.TrimSpace(store.GetSetting("smtp_port", "465")))
	if err != nil || port <= 0 {
		port = 465
	}
	user := strings.TrimSpace(store.GetSetting("smtp_user", ""))
	pass := store.GetSetting("smtp_pass", "")
	sender := strings.TrimSpace(store.GetSetting("smtp_sender", "Xray 节点中心"))
	useSSL := strings.EqualFold(store.GetSetting("smtp_ssl", "true"), "true")

	if host == "" || user == "" || pass == "" {
		return false, "SMTP 邮件发信服务器尚未配置"
	}
	toEmail = strings.TrimSpace(toEmail)
	if toEmail == "" || !strings.Contains(toEmail, "@") || strings.ContainsAny(toEmail, " \t<>\r\n\x00") {
		return false, "收件人邮箱地址格式无效"
	}
	if hasHeaderControlChars(host) || hasHeaderControlChars(user) || strings.ContainsAny(user, " \t<>") {
		return false, "SMTP 配置包含非法控制字符"
	}

	addr := net.JoinHostPort(host, strconv.Itoa(port))
	msg := strings.Join([]string{
		fmt.Sprintf("From: %s <%s>", encodeHeaderUTF8(sender), user),
		fmt.Sprintf("To: <%s>", toEmail),
		fmt.Sprintf("Subject: %s", encodeHeaderUTF8(subject)),
		"MIME-Version: 1.0",
		"Content-Type: text/html; charset=UTF-8",
		"",
		htmlBody,
	}, "\r\n")

	tlsCfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	auth := smtp.PlainAuth("", user, pass, host)
	dialer := &net.Dialer{Timeout: 10 * time.Second}

	var client *smtp.Client
	if useSSL {
		conn, err := tls.DialWithDialer(dialer, "tcp", addr, tlsCfg)
		if err != nil {
			return false, fmt.Sprintf("邮件投递异常: %v", err)
		}
		defer conn.Close()
		client, err = smtp.NewClient(conn, host)
		if err != nil {
			return false, fmt.Sprintf("邮件投递异常: %v", err)
		}
	} else {
		conn, err := dialer.Dial("tcp", addr)
		if err != nil {
			return false, fmt.Sprintf("邮件投递异常: %v", err)
		}
		defer conn.Close()
		client, err = smtp.NewClient(conn, host)
		if err != nil {
			return false, fmt.Sprintf("邮件投递异常: %v", err)
		}
		if err := client.StartTLS(tlsCfg); err != nil {
			return false, fmt.Sprintf("SMTP STARTTLS 失败: %v", err)
		}
	}
	defer client.Quit()

	if err := client.Auth(auth); err != nil {
		return false, fmt.Sprintf("SMTP 认证失败: %v", err)
	}
	if err := client.Mail(user); err != nil {
		return false, fmt.Sprintf("SMTP MAIL 失败: %v", err)
	}
	if err := client.Rcpt(toEmail); err != nil {
		return false, fmt.Sprintf("SMTP RCPT 失败: %v", err)
	}
	wc, err := client.Data()
	if err != nil {
		return false, fmt.Sprintf("SMTP DATA 失败: %v", err)
	}
	if _, err := wc.Write([]byte(msg)); err != nil {
		_ = wc.Close()
		return false, fmt.Sprintf("SMTP 写入失败: %v", err)
	}
	if err := wc.Close(); err != nil {
		return false, fmt.Sprintf("SMTP 发送结束失败: %v", err)
	}
	return true, "邮件发送成功"
}

func SendServerChan(sendKey, title, desp string) (bool, string) {
	k := strings.TrimSpace(sendKey)
	if k == "" {
		return false, "ServerChan SendKey 为空"
	}
	apiURL := fmt.Sprintf("https://sctapi.ftqq.com/%s.send", url.PathEscape(k))
	form := url.Values{}
	form.Set("title", title)
	form.Set("desp", desp)

	req, err := http.NewRequest(http.MethodPost, apiURL, strings.NewReader(form.Encode()))
	if err != nil {
		return false, err.Error()
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Xray-Notify/1.0")
	resp, err := serverChanHTTPClient.Do(req)
	if err != nil {
		return false, fmt.Sprintf("Server酱请求失败: %v", err)
	}
	defer resp.Body.Close()
	var body struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return false, fmt.Sprintf("Server酱响应解析失败: %v", err)
	}
	if body.Code == 0 {
		return true, "Server酱微信推送成功"
	}
	return false, fmt.Sprintf("Server酱返回错误: %s", body.Message)
}

func NotifyUser(u models.User, title, htmlBody, textBody string) (bool, string) {
	if u.NotifyType == "serverchan" && strings.TrimSpace(u.ServerChanKey) != "" {
		if ok, msg := SendServerChan(u.ServerChanKey, title, textBody); ok {
			return true, msg
		}
	}
	if strings.TrimSpace(u.Email) != "" {
		return SendSMTPEmail(u.Email, title, htmlBody)
	}
	return false, "用户未绑定有效的接收方式"
}

func NotifyAdmin(title, htmlBody, textBody string) (bool, string) {
	store := db.Get()
	channel := strings.ToLower(strings.TrimSpace(store.GetSetting("admin_notify_channel", "email")))
	adminEmail := strings.TrimSpace(store.GetSetting("admin_notify_email", ""))
	if adminEmail == "" {
		adminEmail = strings.TrimSpace(store.GetSetting("smtp_user", ""))
	}
	adminSC := strings.TrimSpace(store.GetSetting("admin_serverchan_key", ""))

	sent := false
	var msgs []string
	if (channel == "serverchan" || channel == "all") && adminSC != "" {
		ok, m := SendServerChan(adminSC, title, textBody)
		if ok {
			sent = true
		}
		msgs = append(msgs, "微信: "+m)
	}
	if (channel == "email" || channel == "all") && adminEmail != "" {
		ok, m := SendSMTPEmail(adminEmail, title, htmlBody)
		if ok {
			sent = true
		}
		msgs = append(msgs, "邮件: "+m)
	}
	if sent {
		return true, strings.Join(msgs, "，")
	}
	return false, "管理员未配置有效的接收通道或通知渠道关闭: " + strings.Join(msgs, "，")
}
