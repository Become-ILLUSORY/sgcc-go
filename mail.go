package main

import (
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"
)

// QQ Mail SMTP: smtp.qq.com:465 implicit TLS, auth code as password.
func sendQQMail(cfg Config, subject, htmlBody string) error {
	if cfg.QQEmail == "" || cfg.QQAuthCode == "" {
		return fmt.Errorf("QQ邮箱未配置")
	}
	recipients := parseRecipients(cfg.MailTo)
	if len(recipients) == 0 {
		recipients = []string{cfg.QQEmail}
	}
	msg := buildMail(cfg.QQEmail, strings.Join(recipients, ", "), subject, htmlBody)
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 20 * time.Second},
		"tcp", "smtp.qq.com:465", &tls.Config{ServerName: "smtp.qq.com"})
	if err != nil {
		return fmt.Errorf("连不上 QQ 邮箱服务器，请检查网络后重试")
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(60 * time.Second))
	client, err := smtp.NewClient(conn, "smtp.qq.com")
	if err != nil {
		return fmt.Errorf("连不上 QQ 邮箱服务器，请检查网络后重试")
	}
	return deliverMail(client, "smtp.qq.com", cfg, recipients, msg)
}

// deliverMail runs AUTH/MAIL/RCPT/DATA on an established SMTP client.
// Split out so tests can drive it against a mock SMTP server.
func deliverMail(client *smtp.Client, host string, cfg Config, recipients []string, msg string) error {
	auth := smtp.PlainAuth("", cfg.QQEmail, cfg.QQAuthCode, host)
	if err := client.Auth(auth); err != nil {
		return smtpHumanError("auth", err)
	}
	if err := client.Mail(cfg.QQEmail); err != nil {
		return smtpHumanError("mail", err)
	}
	for _, rcpt := range recipients {
		if err := client.Rcpt(rcpt); err != nil {
			return smtpHumanError("rcpt", err)
		}
	}
	w, err := client.Data()
	if err != nil {
		return smtpHumanError("data", err)
	}
	if _, err := w.Write([]byte(msg)); err != nil {
		return smtpHumanError("write", err)
	}
	if err := w.Close(); err != nil {
		return smtpHumanError("close", err)
	}
	_ = client.Quit()
	return nil
}

// smtpHumanError maps an SMTP failure to an actionable Chinese message.
// Only the numeric status code is logged; server text may echo addresses.
func smtpHumanError(stage string, err error) error {
	code := 0
	var te *textproto.Error
	if errors.As(err, &te) {
		code = te.Code
	}
	log.Printf("mail send failed stage=%s smtp_code=%d", stage, code)
	stageName := map[string]string{
		"auth": "登录邮箱", "mail": "确认发件人", "rcpt": "确认收件人",
		"data": "投递邮件内容", "write": "投递邮件内容", "close": "投递邮件内容",
	}[stage]
	if stageName == "" {
		stageName = stage
	}
	suffix := "（失败阶段：" + stageName + "）"
	switch {
	case code == 535 || code == 534:
		return fmt.Errorf("QQ 邮箱登录失败，请检查邮箱和授权码是否正确"+"%s", suffix)
	case code == 421 || code == 450 || code == 451 || code == 452 || code == 454:
		return fmt.Errorf("QQ 邮箱暂时限制发送（可能发得太频繁），稍等几分钟再试"+"%s", suffix)
	case code == 550 || code == 551 || code == 553:
		return fmt.Errorf("收件邮箱被拒，请检查收件地址是否正确"+"%s", suffix)
	case code == 554:
		return fmt.Errorf("邮件被 QQ 邮箱拦截（内容或频率触发限制），稍等几分钟再试；日报不受影响"+"%s", suffix)
	case code >= 400 && code < 500:
		return fmt.Errorf("QQ 邮箱暂时无法发送（错误码 %d），稍等几分钟再试"+"%s", code, suffix)
	case code >= 500:
		return fmt.Errorf("QQ 邮箱拒绝发送（错误码 %d），请检查邮箱设置和收件地址"+"%s", code, suffix)
	case stage == "auth":
		return fmt.Errorf("QQ 邮箱登录失败，请检查邮箱和授权码是否正确"+"%s", suffix)
	default:
		return fmt.Errorf("邮件发送中断，请检查网络后重试"+"%s", suffix)
	}
}

// encodeWord RFC2047 B-encodes a UTF-8 header value, chunked so each
// encoded-word stays within 75 chars.
func encodeWord(s string) string {
	var words []string
	var chunk []rune
	size := 0
	flush := func() {
		if len(chunk) > 0 {
			words = append(words, "=?UTF-8?B?"+base64.StdEncoding.EncodeToString([]byte(string(chunk)))+"?=")
			chunk, size = nil, 0
		}
	}
	for _, r := range s {
		n := len(string(r))
		if size+n > 42 {
			flush()
		}
		chunk = append(chunk, r)
		size += n
	}
	flush()
	return strings.Join(words, " ")
}

func buildMail(from, to, subject, htmlBody string) string {
	domain := "sgcc-go.local"
	if i := strings.LastIndex(from, "@"); i >= 0 && i+1 < len(from) {
		domain = from[i+1:]
	}
	var idb [12]byte
	_, _ = rand.Read(idb[:])
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s <%s>\r\n", encodeWord("电费日报"), from)
	fmt.Fprintf(&b, "To: %s\r\n", to)
	fmt.Fprintf(&b, "Subject: %s\r\n", encodeWord(subject))
	fmt.Fprintf(&b, "Date: %s\r\n", time.Now().In(shanghai).Format(time.RFC1123Z))
	fmt.Fprintf(&b, "Message-ID: <%s@%s>\r\n", hex.EncodeToString(idb[:]), domain)
	b.WriteString("MIME-Version: 1.0\r\nContent-Type: text/html; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n")
	enc := base64.StdEncoding.EncodeToString([]byte(htmlBody))
	for len(enc) > 76 {
		b.WriteString(enc[:76] + "\r\n")
		enc = enc[76:]
	}
	b.WriteString(enc + "\r\n")
	return b.String()
}

func renderDailyMail(sums []HouseholdSummary, syncErr error) (string, string) {
	now := time.Now().In(shanghai)
	alert := syncErr != nil
	for _, s := range sums {
		if s.LowBalance {
			alert = true
		}
	}
	subject := "电费日报 " + now.Format("2006-01-02")
	if alert {
		subject = "电费提醒 " + now.Format("2006-01-02") + " 请查看"
	}
	var b strings.Builder
	b.WriteString(`<div style="font-family:-apple-system,'PingFang SC','Microsoft YaHei',sans-serif;max-width:640px;margin:0 auto;color:#1f2937">`)
	fmt.Fprintf(&b, `<h2 style="color:#0f766e">电费日报 · %s</h2>`, now.Format("2006年1月2日"))
	if syncErr != nil {
		fmt.Fprintf(&b, `<p style="background:#fef2f2;border:1px solid #fecaca;padding:12px;border-radius:8px;color:#b91c1c">今日同步失败：%s<br>如提示登录过期，请打开控制台重新登录。</p>`, htmlEscape(humanError(syncErr)))
	}
	row := func(label, value string) {
		fmt.Fprintf(&b, `<div style="display:flex;justify-content:space-between;gap:12px;padding:8px 0;border-top:1px solid #f3f4f6"><span style="color:#6b7280;font-size:14px">%s</span><span style="font-size:15px;text-align:right">%s</span></div>`, label, value)
	}
	for _, s := range sums {
		name := s.Household.ConsName
		if name == "" {
			name = "户号 " + s.Household.ConsNoDst
		}
		fmt.Fprintf(&b, `<div style="border:1px solid #e5e7eb;border-radius:12px;padding:16px;margin:12px 0">`)
		fmt.Fprintf(&b, `<div style="font-weight:600;font-size:16px">%s <span style="color:#6b7280;font-weight:400">%s</span></div>`,
			htmlEscape(name), htmlEscape(s.Household.ConsNoDst))
		if s.Snapshot != nil {
			if s.Snapshot.Payable > 0 {
				fmt.Fprintf(&b, `<p style="color:#b91c1c;font-size:22px;font-weight:700;margin:10px 0 4px">应交金额 ¥%.2f</p><p style="color:#b91c1c;margin:0 0 6px;font-size:14px">请尽快交费，避免停电。</p>`, s.Snapshot.Payable)
			} else {
				color := "#0f766e"
				if s.LowBalance {
					color = "#b91c1c"
				}
				fmt.Fprintf(&b, `<p style="color:%s;font-size:22px;font-weight:700;margin:10px 0 4px">余额 ¥%.2f</p>`, color, s.Snapshot.Balance)
				if s.LowBalance {
					b.WriteString(`<p style="color:#b91c1c;margin:0 0 6px;font-size:14px">余额偏低，记得及时充值。</p>`)
				}
			}
		}
		if s.Yesterday != nil {
			y := s.Yesterday
			row("昨日用电", fmt.Sprintf("<b>%.2f 度</b>", y.Total))
			if y.Valley+y.Flat+y.Peak+y.Tip > 0 {
				row("昨日分时", fmt.Sprintf("谷 %.2f · 平 %.2f · 峰 %.2f · 尖 %.2f 度",
					y.Valley, y.Flat, y.Peak, y.Tip))
			}
		} else {
			row("昨日用电", "数据还没出")
		}
		monthVal := fmt.Sprintf("<b>%.2f 度</b>", s.MonthPq)
		if s.MonthFeeEst > 0 {
			monthVal += fmt.Sprintf(" · 预估电费约 ¥%.2f", s.MonthFeeEst)
		}
		row("本月用电", monthVal)
		if s.LastMonthPq > 0 || s.LastMonthFee > 0 {
			row("上月用电", fmt.Sprintf("%.2f 度 · 电费 ¥%.2f", s.LastMonthPq, s.LastMonthFee))
		}
		row("今年累计", fmt.Sprintf("%.2f 度", s.YearPq))
		if s.LatestPay != nil {
			row("最近交费", fmt.Sprintf("%s · ¥%.2f", htmlEscape(s.LatestPay.PayDate), s.LatestPay.Amount))
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(`<p style="color:#9ca3af;font-size:12px">由 sgcc-go 每日 06:25 自动同步发送</p></div>`)
	return subject, b.String()
}

func htmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}

// parseRecipients splits a recipient list on commas/semicolons/whitespace
// (incl. Chinese punctuation), trims and dedups. Empty = sender only.
func parseRecipients(s string) []string {
	fields := strings.FieldsFunc(s, func(r rune) bool {
		switch r {
		case ',', ';', '，', '；', '、', ' ', '\t', '\n', '\r':
			return true
		}
		return false
	})
	seen := map[string]bool{}
	var out []string
	for _, f := range fields {
		f = strings.TrimSpace(f)
		key := strings.ToLower(f)
		if f == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, f)
	}
	return out
}
