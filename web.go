package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"sync"
	"time"
)

type smsEntry struct {
	codeKey, businessType string
	expiresAt             time.Time
	attempts              int
}

type Server struct {
	cfg    *configStore
	store  *Store
	syncer *Syncer
	client *Client

	mu       sync.Mutex
	sessions map[string]time.Time // token -> expiry
	smsKeys  map[string]*smsEntry
	smsLast  map[string]time.Time // phone -> last send (rate limit)
	accessFail map[string][]time.Time
}

func newServer(cfg *configStore, store *Store, syncer *Syncer, client *Client) *Server {
	return &Server{cfg: cfg, store: store, syncer: syncer, client: client,
		sessions: map[string]time.Time{}, smsKeys: map[string]*smsEntry{},
		smsLast: map[string]time.Time{}, accessFail: map[string][]time.Time{}}
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(indexHTML))
	})
	mux.HandleFunc("/api/state", s.auth(s.handleState))
	mux.HandleFunc("/api/setup", postOnly(s.handleSetup))
	mux.HandleFunc("/api/access", postOnly(s.handleAccess))
	mux.HandleFunc("/api/sms", postOnly(s.auth(s.handleSMS)))
	mux.HandleFunc("/api/login", postOnly(s.auth(s.handleLogin)))
	mux.HandleFunc("/api/sync", postOnly(s.auth(s.handleSync)))
	mux.HandleFunc("/api/payments", s.auth(s.handlePayments))
	mux.HandleFunc("/api/mail-test", postOnly(s.auth(s.handleMailTest)))
	mux.HandleFunc("/api/settings", postOnly(s.auth(s.handleSettings)))
	mux.HandleFunc("/api/logout", postOnly(s.auth(s.handleLogout)))
	return mux
}

func postOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "请求方式不对"})
			return
		}
		next(w, r)
	}
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg := s.cfg.get()
		if !cfg.SetupDone {
			writeJSON(w, 200, map[string]any{"setup": false})
			return
		}
		cookie, err := r.Cookie("sgcc_session")
		s.mu.Lock()
		exp, exists := s.sessions[cookieValue(cookie, err)]
		ok := err == nil && exists && time.Now().Before(exp)
		if exists && !ok {
			delete(s.sessions, cookie.Value)
		}
		s.mu.Unlock()
		if !ok {
			writeJSON(w, 401, map[string]any{"error": "请先输入访问密码"})
			return
		}
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func cookieValue(c *http.Cookie, err error) string {
	if err != nil || c == nil {
		return ""
	}
	return c.Value
}

func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	return json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(v)
}

func validEmail(s string) bool {
	if strings.ContainsAny(s, "\r\n") {
		return false
	}
	addr, err := mail.ParseAddress(s)
	return err == nil && addr.Address == s && strings.Contains(s, ".")
}

func (s *Server) newSession(w http.ResponseWriter) {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	token := hex.EncodeToString(b)
	s.mu.Lock()
	s.sessions[token] = time.Now().Add(30 * 24 * time.Hour)
	s.mu.Unlock()
	http.SetCookie(w, &http.Cookie{
		Name: "sgcc_session", Value: token, Path: "/",
		HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 30 * 24 * 3600,
	})
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	if s.cfg.get().SetupDone {
		writeJSON(w, 400, map[string]any{"error": "已经设置过了，直接登录即可"})
		return
	}
	var in struct {
		Password   string  `json:"password"`
		QQEmail    string  `json:"qqEmail"`
		QQAuthCode string  `json:"qqAuthCode"`
		MailTo     string  `json:"mailTo"`
		LowBalance float64 `json:"lowBalance"`
	}
	if err := readJSON(r, &in); err != nil {
		writeJSON(w, 400, map[string]any{"error": "填写内容有误，请检查后重试"})
		return
	}
	if len(in.Password) < 6 {
		writeJSON(w, 400, map[string]any{"error": "请设置至少 6 位的访问密码"})
		return
	}
	if !validEmail(strings.TrimSpace(in.QQEmail)) {
		writeJSON(w, 400, map[string]any{"error": "请填写正确的 QQ 邮箱"})
		return
	}
	if strings.TrimSpace(in.QQAuthCode) == "" {
		writeJSON(w, 400, map[string]any{"error": "请填写 QQ 邮箱授权码（不是 QQ 密码）"})
		return
	}
	for _, rcpt := range parseRecipients(in.MailTo) {
		if !validEmail(rcpt) {
			writeJSON(w, 400, map[string]any{"error": "收件邮箱格式不对：" + rcpt})
			return
		}
	}
	if in.LowBalance <= 0 {
		in.LowBalance = 20
	}
	err := s.cfg.updateIf(func(c *Config) bool {
		if c.SetupDone {
			return false
		}
		c.SetupDone = true
		c.AccessPassHash = hashAccessPassword(in.Password)
		c.QQEmail = in.QQEmail
		c.QQAuthCode = in.QQAuthCode
		c.MailTo = in.MailTo
		c.LowBalanceYuan = in.LowBalance
		return true
	})
	if err == errUpdateAborted {
		writeJSON(w, 400, map[string]any{"error": "已经设置过了，直接登录即可"})
		return
	}
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": "保存设置失败，请重试"})
		return
	}
	s.newSession(w)
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handleAccess(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	_ = readJSON(r, &in)
	cfg := s.cfg.get()
	if !cfg.SetupDone {
		writeJSON(w, 200, map[string]any{"setup": false})
		return
	}
	ip := r.RemoteAddr
	s.mu.Lock()
	recent := s.accessFail[ip][:0]
	for _, t := range s.accessFail[ip] {
		if time.Since(t) < 5*time.Minute {
			recent = append(recent, t)
		}
	}
	s.accessFail[ip] = recent
	blocked := len(recent) >= 10
	s.mu.Unlock()
	if blocked {
		writeJSON(w, 429, map[string]any{"error": "尝试次数太多，请等 5 分钟再试"})
		return
	}
	if !checkAccessPassword(in.Password, cfg.AccessPassHash) {
		s.mu.Lock()
		s.accessFail[ip] = append(s.accessFail[ip], time.Now())
		s.mu.Unlock()
		writeJSON(w, 401, map[string]any{"error": "访问密码不对，请重新输入"})
		return
	}
	s.newSession(w)
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfg.get()
	sums, err := s.syncer.summaries()
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": "读取数据失败，请刷新重试"})
		return
	}
	writeJSON(w, 200, map[string]any{
		"setup": true, "loggedIn": cfg.AOPToken != "",
		"phone": maskPhone(cfg.Phone), "households": sums, "mailTo": cfg.MailTo,
	})
}

func maskPhone(p string) string {
	if len(p) == 11 {
		return p[:3] + "****" + p[7:]
	}
	return p
}

func (s *Server) handleSMS(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Phone string `json:"phone"`
	}
	_ = readJSON(r, &in)
	if !validPhone(in.Phone) {
		writeJSON(w, 400, map[string]any{"error": "请输入正确的 11 位手机号"})
		return
	}
	s.mu.Lock()
	if last, ok := s.smsLast[in.Phone]; ok && time.Since(last) < 60*time.Second {
		s.mu.Unlock()
		writeJSON(w, 429, map[string]any{"error": "验证码发送太频繁，请等一分钟再试"})
		return
	}
	s.smsLast[in.Phone] = time.Now()
	s.mu.Unlock()
	codeKey, bt, err := s.client.SendSMSCodeNative(in.Phone)
	if err != nil {
		writeJSON(w, 502, map[string]any{"error": humanError(err)})
		return
	}
	s.mu.Lock()
	s.smsKeys[in.Phone] = &smsEntry{codeKey: codeKey, businessType: bt,
		expiresAt: time.Now().Add(10 * time.Minute)}
	s.mu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Phone string `json:"phone"`
		Code  string `json:"code"`
	}
	_ = readJSON(r, &in)
	if !validPhone(in.Phone) {
		writeJSON(w, 400, map[string]any{"error": "请输入正确的 11 位手机号"})
		return
	}
	if len(in.Code) < 4 || len(in.Code) > 8 {
		writeJSON(w, 400, map[string]any{"error": "请输入短信验证码"})
		return
	}
	s.mu.Lock()
	entry := s.smsKeys[in.Phone]
	if entry != nil {
		entry.attempts++
		if entry.attempts > 5 || time.Now().After(entry.expiresAt) {
			delete(s.smsKeys, in.Phone)
			entry = nil
		}
	}
	s.mu.Unlock()
	if entry == nil {
		writeJSON(w, 400, map[string]any{"error": "验证码已过期，请重新获取"})
		return
	}
	if err := s.client.LoginSMSNative(in.Phone, in.Code, entry.codeKey, entry.businessType); err != nil {
		writeJSON(w, 502, map[string]any{"error": humanError(err)})
		return
	}
	s.mu.Lock()
	delete(s.smsKeys, in.Phone)
	s.mu.Unlock()
	go func() { _ = s.syncer.SyncAll() }()
	writeJSON(w, 200, map[string]any{"ok": true})
}

func validPhone(p string) bool {
	if len(p) != 11 || p[0] != '1' {
		return false
	}
	for _, c := range p {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func (s *Server) handleSync(w http.ResponseWriter, r *http.Request) {
	if err := s.syncer.SyncAll(); err != nil {
		writeJSON(w, 502, map[string]any{"error": humanError(err)})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handlePayments(w http.ResponseWriter, r *http.Request) {
	consNo := r.URL.Query().Get("consNo")
	page, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || page < 1 {
		page = 1
	}
	if page > 10000 {
		page = 10000
	}
	list, total, err := s.store.paymentsPage(consNo, page, 20)
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": "读取交费记录失败，请刷新重试"})
		return
	}
	if list == nil {
		list = []Payment{}
	}
	writeJSON(w, 200, map[string]any{"list": list, "total": total, "page": page})
}

func (s *Server) handleMailTest(w http.ResponseWriter, r *http.Request) {
	sums, _ := s.syncer.summaries()
	subject, body := renderDailyMail(sums, nil)
	if err := sendQQMail(s.cfg.get(), ""+subject, body); err != nil {
		writeJSON(w, 502, map[string]any{"error": humanError(err)})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		MailTo string `json:"mailTo"`
	}
	if err := readJSON(r, &in); err != nil {
		writeJSON(w, 400, map[string]any{"error": "保存失败，请重试"})
		return
	}
	for _, rcpt := range parseRecipients(in.MailTo) {
		if !validEmail(rcpt) {
			writeJSON(w, 400, map[string]any{"error": "收件邮箱格式不对：" + rcpt})
			return
		}
	}
	if err := s.cfg.update(func(c *Config) { c.MailTo = in.MailTo }); err != nil {
		writeJSON(w, 500, map[string]any{"error": "读取数据失败，请刷新重试"})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "recipients": parseRecipients(in.MailTo)})
}

// handleLogout clears the hosted SGCC session so the user can log in
// again (e.g. token expired or switching account). Local history and
// mail settings are kept.
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	err := s.cfg.update(func(c *Config) {
		c.Phone = ""
		c.AOPToken = ""
		c.AccessToken = ""
		c.RefreshToken = ""
		c.AccessExpiry = 0
		c.UserID = ""
		c.OpenID = ""
	})
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": "读取数据失败，请刷新重试"})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}
