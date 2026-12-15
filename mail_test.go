package main

import (
	"bufio"
	"encoding/base64"
	"io"
	"mime"
	"net"
	"net/smtp"
	"strings"
	"testing"
	"time"
)

// mockSMTP serves one session; dataReply is sent after the message body.
func mockSMTP(t *testing.T, dataReply string) (addr string, captured chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	captured = make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		send := func(s string) { conn.Write([]byte(s + "\r\n")) }
		send("220 mock ESMTP")
		var body strings.Builder
		inData := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if inData {
				if strings.TrimRight(line, "\r\n") == "." {
					inData = false
					captured <- body.String()
					send(dataReply)
					continue
				}
				body.WriteString(line)
				continue
			}
			switch {
			case strings.HasPrefix(line, "EHLO"), strings.HasPrefix(line, "HELO"):
				send("250-mock")
				send("250 AUTH PLAIN")
			case strings.HasPrefix(line, "AUTH"):
				send("235 ok")
			case strings.HasPrefix(line, "MAIL"), strings.HasPrefix(line, "RCPT"):
				send("250 ok")
			case strings.HasPrefix(line, "DATA"):
				send("354 go")
				inData = true
			case strings.HasPrefix(line, "QUIT"):
				send("221 bye")
				return
			default:
				send("250 ok")
			}
		}
	}()
	return ln.Addr().String(), captured
}

func TestBuildMailHeaders(t *testing.T) {
	msg := buildMail("a@qq.com", "b@qq.com", "电费日报 2026-12-15（测试）", "<p>hi</p>")
	head := strings.SplitN(msg, "\r\n\r\n", 2)[0]
	for _, want := range []string{"From: =?UTF-8?B?", "<a@qq.com>", "Subject: =?UTF-8?B?", "Date: ", "Message-ID: <", "@qq.com>"} {
		if !strings.Contains(head, want) {
			t.Fatalf("header missing %q in:\n%s", want, head)
		}
	}
	dec := &mime.WordDecoder{CharsetReader: func(_ string, r io.Reader) (io.Reader, error) { return r, nil }}
	for _, line := range strings.Split(head, "\r\n") {
		if strings.HasPrefix(line, "Subject: ") {
			got, err := dec.DecodeHeader(strings.TrimPrefix(line, "Subject: "))
			if err != nil || got != "电费日报 2026-12-15（测试）" {
				t.Fatalf("subject round-trip = %q err=%v", got, err)
			}
		}
	}
}

func TestDeliverMailMockSMTP(t *testing.T) {
	addr, captured := mockSMTP(t, "250 queued")
	client, err := smtp.Dial(addr)
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{QQEmail: "a@qq.com", QQAuthCode: "x"}
	msg := buildMail(cfg.QQEmail, "b@qq.com", "电费日报（测试）", "<p>hi</p>")
	if err := deliverMail(client, "127.0.0.1", cfg, []string{"b@qq.com"}, msg); err != nil {
		t.Fatal(err)
	}
	got := <-captured
	if !strings.Contains(got, "Subject: =?UTF-8?B?") {
		t.Fatalf("captured mail missing encoded subject:\n%s", got)
	}
}

func TestDeliverMailErrorMapping(t *testing.T) {
	addr, _ := mockSMTP(t, "554 rejected by policy")
	client, err := smtp.Dial(addr)
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{QQEmail: "a@qq.com", QQAuthCode: "x"}
	err = deliverMail(client, "127.0.0.1", cfg, []string{"b@qq.com"}, buildMail(cfg.QQEmail, "b@qq.com", "s", "b"))
	if err == nil || !strings.Contains(err.Error(), "拦截") || !strings.Contains(err.Error(), "失败阶段：投递邮件内容") {
		t.Fatalf("554 mapping = %v", err)
	}
}

func TestBuildMailBase64BodyAndCRLF(t *testing.T) {
	body := "<div>余额 ¥89.01</div>\n<p>" + strings.Repeat("用电量详细数据", 40) + "</p>"
	msg := buildMail("a@qq.com", "b@qq.com, c@163.com", "电费日报（测试）", body)
	if strings.Contains(strings.ReplaceAll(msg, "\r\n", ""), "\n") {
		t.Fatal("bare LF in message")
	}
	for _, line := range strings.Split(msg, "\r\n") {
		if len(line) > 998 {
			t.Fatalf("overlong line %d", len(line))
		}
	}
	parts := strings.SplitN(msg, "\r\n\r\n", 2)
	if len(parts) != 2 || !strings.Contains(parts[0], "Content-Transfer-Encoding: base64") {
		t.Fatalf("missing base64 CTE:\n%s", parts[0])
	}
	if !strings.Contains(parts[0], "To: b@qq.com, c@163.com") {
		t.Fatalf("multi-recipient To wrong:\n%s", parts[0])
	}
	for _, line := range strings.Split(parts[0], "\r\n") {
		if strings.HasPrefix(line, "Date: ") {
			if _, err := time.Parse(time.RFC1123Z, strings.TrimPrefix(line, "Date: ")); err != nil {
				t.Fatalf("Date parse: %v", err)
			}
		}
	}
	for _, line := range strings.Split(strings.TrimRight(parts[1], "\r\n"), "\r\n") {
		if len(line) > 76 {
			t.Fatalf("base64 line too long %d", len(line))
		}
	}
	dec, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(parts[1], "\r\n", ""))
	if err != nil || string(dec) != body {
		t.Fatalf("body round-trip err=%v got=%q", err, dec)
	}
}
