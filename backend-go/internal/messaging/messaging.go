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
	addr := net.JoinHostPort(m.cfg.Host, strconv.Itoa(m.cfg.Port))
	var auth smtp.Auth
	if m.cfg.Username != "" {
		auth = smtp.PlainAuth("", m.cfg.Username, m.cfg.Password, m.cfg.Host)
	}
	msg := buildMIME(m.cfg.From, to, subject, html, text)

	// Port 465 uses implicit TLS; otherwise opportunistic STARTTLS.
	if m.cfg.Port == 465 {
		conn, err := tls.Dial("tcp", addr, &tls.Config{ServerName: m.cfg.Host, MinVersion: tls.VersionTLS12})
		if err != nil {
			return err
		}
		c, err := smtp.NewClient(conn, m.cfg.Host)
		if err != nil {
			return err
		}
		defer c.Close()
		if auth != nil {
			if err := c.Auth(auth); err != nil {
				return err
			}
		}
		// The SMTP envelope wants a bare address; the display name belongs only
		// in the From header.
		if err := c.Mail(extractEmail(m.cfg.From)); err != nil {
			return err
		}
		if err := c.Rcpt(to); err != nil {
			return err
		}
		w, err := c.Data()
		if err != nil {
			return err
		}
		if _, err := w.Write([]byte(msg)); err != nil {
			return err
		}
		if err := w.Close(); err != nil {
			return err
		}
		return c.Quit()
	}
	c, err := smtp.Dial(addr)
	if err != nil {
		return err
	}
	defer c.Close()
	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(&tls.Config{ServerName: m.cfg.Host, MinVersion: tls.VersionTLS12}); err != nil {
			return err
		}
	}
	if auth != nil {
		if err := c.Auth(auth); err != nil {
			return err
		}
	}
	if err := c.Mail(extractEmail(m.cfg.From)); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write([]byte(msg)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

func buildMIME(from, to, subject, html, text string) string {
	boundary := "of-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	var b strings.Builder
	b.WriteString("From: " + from + "\r\n")
	b.WriteString("To: " + to + "\r\n")
	b.WriteString("Subject: " + encodeHeader(subject) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Date: " + time.Now().Format(time.RFC1123Z) + "\r\n")
	b.WriteString("Content-Type: multipart/alternative; boundary=\"" + boundary + "\"\r\n\r\n")
	b.WriteString("--" + boundary + "\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n" + text + "\r\n")
	b.WriteString("--" + boundary + "\r\nContent-Type: text/html; charset=UTF-8\r\n\r\n" + html + "\r\n")
	b.WriteString("--" + boundary + "--\r\n")
	return b.String()
}

func encodeHeader(s string) string {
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
