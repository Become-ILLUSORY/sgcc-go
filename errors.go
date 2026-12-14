package main

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// ErrLoginExpired marks upstream business errors that mean the hosted
// session is no longer valid; UI/mail translate it to a re-login hint.
var ErrLoginExpired = errors.New("登录已过期，请重新登录")

// stripURLError removes the URL from *url.Error so credentials carried
// in query strings (authorize rsi=token) never reach logs/UI/mail.
func stripURLError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

func isLoginExpiredCode(rc string) bool {
	switch rc {
	case "0201", "10010", "10002", "-200", "-201":
		return true
	}
	return false
}

// checkBiz returns ErrLoginExpired or a plain-language error when the
// upstream resultCode is present and not success. Missing code (some
// endpoints omit srvrt) is tolerated for backward compatibility.
func checkBiz(resp map[string]any) error {
	rc := resultCode(resp)
	if rc == "" || rc == "0000" {
		return nil
	}
	if isLoginExpiredCode(rc) {
		return ErrLoginExpired
	}
	msg := resultMessage(resp)
	if msg != "" {
		return fmt.Errorf("国网服务返回异常：%s", msg)
	}
	return fmt.Errorf("国网服务暂时不可用，请稍后再试")
}

// humanError translates internal errors for the UI. Detail stays in
// server logs (sanitized); users only see actionable Chinese.
func humanError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, ErrLoginExpired) {
		return "登录已过期，请退出后重新登录"
	}
	s := err.Error()
	// Already plain-language Chinese messages pass through.
	if containsCJK(s) && !strings.Contains(s, "http") && !strings.Contains(s, "/osg-") && !strings.Contains(s, "SQL") {
		return s
	}
	switch {
	case strings.Contains(s, "not logged in"):
		return "还没有登录国网账号，请先登录"
	case strings.Contains(s, "no bound households"):
		return "这个账号还没有绑定户号，请先在网上国网绑定"
	case strings.Contains(s, "timeout"), strings.Contains(s, "deadline"):
		return "国网服务响应超时，请稍后再试"
	case strings.Contains(s, "connection"), strings.Contains(s, "dial"), strings.Contains(s, "no such host"), strings.Contains(s, "TLS"), strings.Contains(s, "tls"):
		return "连不上服务，请检查网络后重试"
	case strings.Contains(s, "HTTP 4"), strings.Contains(s, "HTTP 5"):
		return "国网服务暂时不可用，请稍后再试"
	}
	return "操作失败，请稍后再试"
}

func containsCJK(s string) bool {
	for _, r := range s {
		if r >= 0x4e00 && r <= 0x9fff {
			return true
		}
	}
	return false
}

// sanitizeForLog strips URLs and long digit/alnum runs (tokens, phone
// numbers, household numbers) from messages persisted to sync_log.
func sanitizeForLog(s string) string {
	fields := strings.Fields(s)
	for i, f := range fields {
		if strings.Contains(f, "://") || strings.Contains(f, "rsi=") {
			fields[i] = "[url]"
			continue
		}
		digits := 0
		for _, r := range f {
			if r >= '0' && r <= '9' {
				digits++
			}
		}
		if digits >= 8 && len(f) >= 8 {
			fields[i] = "[redacted]"
		}
	}
	return strings.Join(fields, " ")
}
