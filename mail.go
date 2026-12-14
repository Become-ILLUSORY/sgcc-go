package main

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/smtp"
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
	auth := smtp.PlainAuth("", cfg.QQEmail, cfg.QQAuthCode, "smtp.qq.com")
	if err := client.Auth(auth); err != nil {
		return fmt.Errorf("QQ 邮箱登录失败，请检查邮箱和授权码是否正确")
	}
	if err := client.Mail(cfg.QQEmail); err != nil {
		return fmt.Errorf("邮件发送失败，请检查 QQ 邮箱设置")
	}
	for _, rcpt := range recipients {
		if err := client.Rcpt(rcpt); err != nil {
			return fmt.Errorf("收件邮箱 %s 被拒，请检查地址是否正确", rcpt)
		}
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("邮件发送失败，请稍后再试")
	}
	if _, err := w.Write([]byte(msg)); err != nil {
		return fmt.Errorf("邮件发送失败，请稍后再试")
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("邮件发送失败，请稍后再试")
	}
	_ = client.Quit()
	return nil
}

func buildMail(from, to, subject, htmlBody string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nSubject: %s\r\n", from, to, subject)
	b.WriteString("MIME-Version: 1.0\r\nContent-Type: text/html; charset=UTF-8\r\n\r\n")
	b.WriteString(htmlBody)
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
				fmt.Fprintf(&b, `<p style="color:#b91c1c;font-size:20px;margin:8px 0">应交金额 ¥%.2f</p>`, s.Snapshot.Payable)
			} else {
				color := "#0f766e"
				if s.LowBalance {
					color = "#b91c1c"
				}
				fmt.Fprintf(&b, `<p style="color:%s;font-size:20px;margin:8px 0">余额 ¥%.2f%s</p>`,
					color, s.Snapshot.Balance, map[bool]string{true: "（余额偏低）", false: ""}[s.LowBalance])
			}
			fmt.Fprintf(&b, `<p style="margin:4px 0;color:#374151">上期电费 ¥%.2f · 上期电量 %.2f 度</p>`,
				s.Snapshot.LastMonthFee, s.Snapshot.LastMonthPq)
		}
		if s.YesterdayPq != nil {
			fmt.Fprintf(&b, `<p style="margin:4px 0;color:#374151">昨日用电 %.2f 度</p>`, *s.YesterdayPq)
		}
		fmt.Fprintf(&b, `<p style="margin:4px 0;color:#374151">本月用电 %.2f 度 · 今年累计 %.2f 度</p>`, s.MonthPq, s.YearPq)
		if s.LatestPay != nil {
			fmt.Fprintf(&b, `<p style="margin:4px 0;color:#6b7280">最近交费：%s ¥%.2f</p>`,
				htmlEscape(s.LatestPay.PayDate), s.LatestPay.Amount)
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
