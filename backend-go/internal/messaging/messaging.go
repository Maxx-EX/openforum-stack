// Package messaging implements the pluggable email and SMS delivery adapters.
// Every adapter reports Configured() so the API can return an explicit
// "not configured" error instead of pretending a message was sent.
package messaging

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/openforum/openforum/backend-go/internal/config"
)

// ----------------------------------------------------------------------------
// Email
// ----------------------------------------------------------------------------

// Mailer sends transactional email through SMTP, SendGrid or a log-only driver.
type Mailer struct {
	cfg    config.MailConfig
	client *http.Client
}

// NewMailer builds the configured email driver.
func NewMailer(cfg config.MailConfig) *Mailer {
	return &Mailer{cfg: cfg, client: &http.Client{Timeout: 15 * time.Second}}
}

// Driver returns the active driver name.
func (m *Mailer) Driver() string { return m.cfg.Driver }

// Configured reports whether the driver can actually deliver mail.
func (m *Mailer) Configured() bool {
	switch m.cfg.Driver {
	case "smtp":
		return m.cfg.Host != "" && m.cfg.From != ""
	case "sendgrid":
		return m.cfg.APIKey != "" && m.cfg.From != ""
	case "log":
		return true // development sink
	default:
		return false
	}
}

// Send delivers one message.
func (m *Mailer) Send(ctx context.Context, to, subject, html, text string) error {
	if !m.Configured() {
		return errors.New("email driver is not configured")
	}
	switch m.cfg.Driver {
	case "smtp":
		return m.sendSMTP(to, subject, html, text)
	case "sendgrid":
		return m.sendSendGrid(ctx, to, subject, html, text)
	case "log":
		log.Info().Str("to", to).Str("subject", subject).Msg("email (log driver, not delivered)")
		return nil
	}
	return fmt.Errorf("unsupported mail driver %q", m.cfg.Driver)
}

func (m *Mailer) sendSMTP(to, subject, html, text string) error {
	host, port := normalizeSMTPHost(m.cfg.Host, m.cfg.Port)
	if host == "" {
		return errors.New("SMTP 主机为空")
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))

	// Encryption is explicit now. Previously we only looked at the port, so a
	// 587 server that wants SSL (or a 465 one behind a proxy) failed with an
	// opaque handshake error. Empty keeps the old port-based guess.
	mode := strings.ToLower(strings.TrimSpace(m.cfg.Encryption))
	switch mode {
	case "ssl", "tls", "smtps":
		mode = "ssl"
	case "starttls", "tls_starttls":
		mode = "starttls"
	case "none", "plain", "off":
		mode = "none"
	case "":
		if port == 465 {
			mode = "ssl"
		} else {
			mode = "starttls"
		}
	default:
		return fmt.Errorf("未知的加密方式 %q（可选 ssl / starttls / none）", m.cfg.Encryption)
	}

	dialer := &net.Dialer{Timeout: 12 * time.Second}
	var conn net.Conn
	var err error
	if mode == "ssl" {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr,
			&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return smtpFriendly(err, mode, port)
	}
	defer conn.Close()
	// One deadline covers greeting, auth and the DATA phase: a stuck server must
	// not hold the HTTP request that triggered the mail.
	_ = conn.SetDeadline(time.Now().Add(45 * time.Second))

	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return smtpFriendly(err, mode, port)
	}
	defer c.Close()

	if mode == "starttls" {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return fmt.Errorf("服务器没有提供 STARTTLS：请把加密方式改成 SSL（通常配 465 端口）")
		}
		if err := c.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
			return smtpFriendly(err, mode, port)
		}
	}

	if m.cfg.Username != "" {
		auth := smtp.PlainAuth("", m.cfg.Username, m.cfg.Password, host)
		if err := c.Auth(auth); err != nil {
			return smtpFriendly(err, mode, port)
		}
	}

	from := extractEmail(m.cfg.From)
	if from == "" {
		from = strings.TrimSpace(m.cfg.Username)
	}
	if err := c.Mail(from); err != nil {
		return smtpFriendly(fmt.Errorf("MAIL FROM <%s>: %w", from, err), mode, port)
	}
	if err := c.Rcpt(to); err != nil {
		return smtpFriendly(fmt.Errorf("RCPT TO <%s>: %w", to, err), mode, port)
	}
	w, err := c.Data()
	if err != nil {
		return smtpFriendly(err, mode, port)
	}
	if _, err := w.Write([]byte(buildMIME(from, to, subject, html, text))); err != nil {
		return smtpFriendly(err, mode, port)
	}
	if err := w.Close(); err != nil {
		return smtpFriendly(err, mode, port)
	}
	if err := c.Quit(); err != nil {
		// Some providers close right after accepting DATA; the message is
		// already queued, so a QUIT error is not a delivery failure.
		log.Debug().Err(err).Msg("smtp quit after delivery")
	}
	return nil
}

// normalizeSMTPHost accepts what people actually paste into the host field:
// "smtp.qq.com", "smtp.qq.com:465", "smtps://smtp.qq.com". The port argument
// wins unless the host itself carries one.
func normalizeSMTPHost(raw string, port int) (string, int) {
	h := strings.TrimSpace(raw)
	h = strings.TrimPrefix(h, "smtps://")
	h = strings.TrimPrefix(h, "smtp://")
	h = strings.TrimPrefix(h, "tls://")
	h = strings.TrimSuffix(h, "/")
	if i := strings.LastIndex(h, ":"); i > 0 && !strings.Contains(h[i:], "]") {
		if p, err := strconv.Atoi(h[i+1:]); err == nil && p > 0 && p < 65536 {
			port = p
			h = h[:i]
		}
	}
	if port <= 0 || port > 65535 {
		port = 587
	}
	return strings.TrimSpace(h), port
}

// smtpFriendly turns terse Go/network errors into something an administrator
// can act on, while keeping the raw error for logs and the API payload.
func smtpFriendly(err error, mode string, port int) error {
	raw := err.Error()
	low := strings.ToLower(raw)
	hint := ""
	switch {
	case strings.Contains(low, "535") || strings.Contains(low, "authentication failed") ||
		strings.Contains(low, "username and password not accepted"):
		hint = "账号或授权码不正确：这里要填邮箱的 SMTP 授权码，不是登录密码"
	case strings.Contains(low, "550") || strings.Contains(low, "553") ||
		strings.Contains(low, "sender address rejected") || strings.Contains(low, "mail from"):
		hint = "发件地址被拒绝：发件人要等于登录邮箱，或该邮箱未开启 SMTP 发信"
	case strings.Contains(low, "timeout") || strings.Contains(low, "deadline exceeded"):
		hint = "连接超时：端口和加密方式大概率不匹配（465 用 SSL，587 用 STARTTLS）"
	case strings.Contains(low, "certificate") || strings.Contains(low, "x509"):
		hint = "证书校验失败：主机名与证书不一致，或服务器用了自签证书"
	case strings.Contains(low, "no such host") || strings.Contains(low, "connection refused") ||
		strings.Contains(low, "network is unreachable"):
		hint = "连不上邮件服务器：检查主机、端口与服务器出网权限"
	case strings.Contains(low, "eof") || strings.Contains(low, "broken pipe"):
		hint = "服务器在握手阶段断开：通常是加密方式选错（可试 SSL/465）"
	}
	if hint == "" {
		hint = fmt.Sprintf("发信失败（加密方式 %s，端口 %d）", mode, port)
	}
	return fmt.Errorf("%s；原始错误：%s", hint, raw)
}

func buildMIME(from, to, subject, html, text string) string {
	boundary := "of-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	host := "openforum.local"
	if i := strings.IndexByte(from, '@'); i > 0 {
		host = from[i+1:]
	}
	var b strings.Builder
	b.WriteString("From: " + formatAddress(from) + "\r\n")
	b.WriteString("To: " + formatAddress(to) + "\r\n")
	b.WriteString("Subject: " + encodeHeader(subject) + "\r\n")
	b.WriteString("Date: " + time.Now().Format(time.RFC1123Z) + "\r\n")
	b.WriteString("Message-ID: <" + strconv.FormatInt(time.Now().UnixNano(), 36) + "." +
		strconv.FormatInt(time.Now().Unix()%100000, 36) + "@" + host + ">\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("X-Mailer: OpenForum\r\n")
	b.WriteString("Content-Type: multipart/alternative; boundary=\"" + boundary + "\"\r\n\r\n")
	b.WriteString("--" + boundary + "\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
	b.WriteString(wrapBase64(text))
	b.WriteString("\r\n--" + boundary + "\r\n")
	b.WriteString("Content-Type: text/html; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
	b.WriteString(wrapBase64(html))
	b.WriteString("\r\n--" + boundary + "--\r\n")
	return b.String()
}

// wrapBase64 keeps lines inside the 76-character SMTP limit; long single lines
// are a classic reason Chinese mail renders as a wall of garbled characters.
func wrapBase64(s string) string {
	enc := base64.StdEncoding.EncodeToString([]byte(s))
	var b strings.Builder
	for len(enc) > 76 {
		b.WriteString(enc[:76] + "\r\n")
		enc = enc[76:]
	}
	b.WriteString(enc)
	return b.String()
}

// formatAddress encodes a non-ASCII display name so QQ/163/Outlook show the
// brand instead of mojibake.
func formatAddress(s string) string {
	addr := extractEmail(s)
	name := extractName(s)
	if name == "" || addr == "" {
		return strings.TrimSpace(s)
	}
	if name == addr {
		return addr
	}
	return encodeHeader(name) + " <" + addr + ">"
}

func encodeHeader(s string) string {
	// ASCII-only subjects stay readable in clients; anything else is encoded.
	ascii := true
	for _, r := range s {
		if r > 126 || r < 32 {
			ascii = false
			break
		}
	}
	if ascii {
		return s
	}
	return "=?UTF-8?B?" + base64.StdEncoding.EncodeToString([]byte(s)) + "?="
}

func (m *Mailer) sendSendGrid(ctx context.Context, to, subject, html, text string) error {
	payload := map[string]interface{}{
		"personalizations": []map[string]interface{}{{"to": []map[string]string{{"email": to}}}},
		"from":             map[string]string{"email": extractEmail(m.cfg.From), "name": extractName(m.cfg.From)},
		"subject":          subject,
		"content": []map[string]string{
			{"type": "text/plain", "value": text},
			{"type": "text/html", "value": html},
		},
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.sendgrid.com/v3/mail/send", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+m.cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := m.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("sendgrid: %s: %s", resp.Status, string(raw))
	}
	return nil
}

func extractEmail(s string) string {
	if i := strings.IndexByte(s, '<'); i >= 0 {
		if j := strings.IndexByte(s[i:], '>'); j > 0 {
			return s[i+1 : i+j]
		}
	}
	return strings.TrimSpace(s)
}

func extractName(s string) string {
	if i := strings.IndexByte(s, '<'); i > 0 {
		return strings.TrimSpace(s[:i])
	}
	return ""
}

// ----------------------------------------------------------------------------
// SMS
// ----------------------------------------------------------------------------

// SMSSender delivers verification codes.
type SMSSender struct {
	cfg    config.SMSConfig
	client *http.Client
}

// NewSMS builds the configured SMS driver.
func NewSMS(cfg config.SMSConfig) *SMSSender {
	return &SMSSender{cfg: cfg, client: &http.Client{Timeout: 10 * time.Second}}
}

// Driver returns the driver name.
func (s *SMSSender) Driver() string { return s.cfg.Driver }

// Configured reports whether the driver has credentials.
func (s *SMSSender) Configured() bool {
	switch s.cfg.Driver {
	case "aliyun":
		return s.cfg.AccessKey != "" && s.cfg.AccessSecret != "" && s.cfg.SignName != "" && s.cfg.Template != ""
	case "tencent":
		return s.cfg.AccessKey != "" && s.cfg.AccessSecret != "" && s.cfg.Template != ""
	case "huawei":
		return s.cfg.Endpoint != "" && s.cfg.AccessKey != ""
	case "http":
		return s.cfg.Endpoint != ""
	case "log":
		return true
	}
	return false
}

// SendCode delivers one verification code.
func (s *SMSSender) SendCode(ctx context.Context, phone, code, purpose string) error {
	if !s.Configured() {
		return errors.New("sms driver is not configured")
	}
	switch s.cfg.Driver {
	case "aliyun":
		return s.sendAliyun(ctx, phone, code)
	case "tencent", "huawei", "http":
		return s.sendGenericHTTP(ctx, phone, code, purpose)
	case "log":
		log.Info().Str("phone", maskPhone(phone)).Str("purpose", purpose).Msg("sms (log driver, not delivered)")
		return nil
	}
	return fmt.Errorf("unsupported sms driver %q", s.cfg.Driver)
}

// sendAliyun implements the Aliyun Dysmsapi RPC signature (HMAC-SHA1).
func (s *SMSSender) sendAliyun(ctx context.Context, phone, code string) error {
	params := map[string]string{
		"AccessKeyId":      s.cfg.AccessKey,
		"Action":           "SendSms",
		"Format":           "JSON",
		"PhoneNumbers":     phone,
		"RegionId":         "cn-hangzhou",
		"SignName":         s.cfg.SignName,
		"SignatureMethod":  "HMAC-SHA1",
		"SignatureNonce":   strconv.FormatInt(time.Now().UnixNano(), 10),
		"SignatureVersion": "1.0",
		"TemplateCode":     s.cfg.Template,
		"TemplateParam":    fmt.Sprintf(`{"code":"%s"}`, code),
		"Timestamp":        time.Now().UTC().Format("2006-01-02T15:04:05Z"),
		"Version":          "2017-05-25",
	}
	canonical := canonicalQuery(params)
	stringToSign := "POST&%2F&" + percentEncode(canonical)
	mac := hmac.New(sha1.New, []byte(s.cfg.AccessSecret+"&"))
	mac.Write([]byte(stringToSign))
	params["Signature"] = base64.StdEncoding.EncodeToString(mac.Sum(nil))

	form := url.Values{}
	for k, v := range params {
		form.Set(k, v)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://dysmsapi.aliyuncs.com/", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("aliyun sms: %s: %s", resp.Status, string(raw))
	}
	var out struct {
		Code    string `json:"Code"`
		Message string `json:"Message"`
	}
	if err := json.Unmarshal(raw, &out); err == nil && out.Code != "OK" {
		return fmt.Errorf("aliyun sms: %s %s", out.Code, out.Message)
	}
	return nil
}

func percentEncode(s string) string {
	e := url.QueryEscape(s)
	e = strings.ReplaceAll(e, "+", "%20")
	e = strings.ReplaceAll(e, "*", "%2A")
	e = strings.ReplaceAll(e, "%7E", "~")
	return e
}

func canonicalQuery(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(percentEncode(k))
		b.WriteByte('=')
		b.WriteString(percentEncode(params[k]))
	}
	return b.String()
}

// sendGenericHTTP posts a JSON payload to a deployment-specific endpoint.
func (s *SMSSender) sendGenericHTTP(ctx context.Context, phone, code, purpose string) error {
	payload, _ := json.Marshal(map[string]string{
		"phone": phone, "code": code, "purpose": purpose,
		"sign": s.cfg.SignName, "template": s.cfg.Template,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.Endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if s.cfg.AccessKey != "" {
		req.Header.Set("Authorization", "Bearer "+s.cfg.AccessKey)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("sms http: %s: %s", resp.Status, string(raw))
	}
	return nil
}

func maskPhone(p string) string {
	if len(p) <= 4 {
		return "***"
	}
	return p[:3] + "****" + p[len(p)-4:]
}
