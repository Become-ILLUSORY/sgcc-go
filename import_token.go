package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Mini-program SMS login (c20/f06) requires a real WeChat jsCode as
// pidCode: probing showed empty -> 0300 参数异常, fake non-empty passes
// parameter checks but real login then fails 0204 获取信息失败 because
// the server exchanges pidCode with WeChat. Outside WeChat we cannot
// mint a jsCode, so the supported login path is importing the session
// token from a one-time capture of the official mini program (the full
// AOP token appears as the rsi query parameter of the OAuth authorize
// request). The HAR is parsed locally on the user's host; the token is
// stored in the encrypted config and never logged.

type harFile struct {
	Log struct {
		Entries []struct {
			Request struct {
				URL string `json:"url"`
			} `json:"request"`
		} `json:"entries"`
	} `json:"log"`
}

func extractTokenFromHAR(raw []byte) (string, error) {
	var har harFile
	if err := json.Unmarshal(raw, &har); err != nil {
		return "", fmt.Errorf("HAR 文件解析失败")
	}
	for _, e := range har.Log.Entries {
		u, err := url.Parse(e.Request.URL)
		if err != nil {
			continue
		}
		if strings.Contains(u.Path, "/oauth2/oauth/authorize") {
			if rsi := u.Query().Get("rsi"); len(rsi) >= 32 {
				return rsi, nil
			}
		}
	}
	return "", fmt.Errorf("HAR 里没找到登录态：请在微信小程序里打开一次首页（触发 authorize 请求）后再抓包导出")
}

func (s *Server) handleImportToken(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 64<<20))
	if err != nil {
		writeJSON(w, 400, map[string]any{"error": "读取上传失败"})
		return
	}
	token := ""
	if strings.HasPrefix(strings.TrimSpace(string(raw)), "{") {
		token, err = extractTokenFromHAR(raw)
		if err != nil {
			writeJSON(w, 400, map[string]any{"error": err.Error()})
			return
		}
	} else {
		token = strings.TrimSpace(string(raw))
		if len(token) < 32 {
			writeJSON(w, 400, map[string]any{"error": "token 长度不对"})
			return
		}
	}
	if err := s.cfg.update(func(c *Config) {
		c.AOPToken = token
		c.AccessToken = ""
		c.AccessExpiry = 0
	}); err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	if err := s.client.InitData(); err != nil {
		writeJSON(w, 502, map[string]any{"error": "登录态无效或已过期，请重新抓包: " + err.Error()})
		return
	}
	if err := s.client.refreshAccessToken(); err != nil {
		writeJSON(w, 502, map[string]any{"error": "OAuth token 获取失败: " + err.Error()})
		return
	}
	go func() { _ = s.syncer.SyncAll() }()
	writeJSON(w, 200, map[string]any{"ok": true})
}
