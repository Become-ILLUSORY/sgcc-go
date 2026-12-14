package main

import (
	"strings"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
)

type Server struct {
	cfg    *configStore
	store  *Store
	syncer *Syncer
	client *Client

	mu       sync.Mutex
	sessions map[string]bool
	smsKeys  map[string][2]string // phone -> {codeKey, businessType}
}

func newServer(cfg *configStore, store *Store, syncer *Syncer, client *Client) *Server {
	return &Server{cfg: cfg, store: store, syncer: syncer, client: client,
		sessions: map[string]bool{}, smsKeys: map[string][2]string{}}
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
	mux.HandleFunc("/api/setup", s.handleSetup)
	mux.HandleFunc("/api/access", s.handleAccess)
	mux.HandleFunc("/api/sms", s.auth(s.handleSMS))
	mux.HandleFunc("/api/login", s.auth(s.handleLogin))
	mux.HandleFunc("/api/sync", s.auth(s.handleSync))
	mux.HandleFunc("/api/payments", s.auth(s.handlePayments))
	mux.HandleFunc("/api/mail-test", s.auth(s.handleMailTest))
	mux.HandleFunc("/api/settings", s.auth(s.handleSettings))
	mux.HandleFunc("/api/logout", s.auth(s.handleLogout))
	return mux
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
		ok := err == nil && s.sessions[cookie.Value]
		s.mu.Unlock()
		if !ok {
			writeJSON(w, 401, map[string]any{"error": "unauthorized"})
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

func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(v)
}

func (s *Server) newSession(w http.ResponseWriter) {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	token := hex.EncodeToString(b)
	s.mu.Lock()
	s.sessions[token] = true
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
	if err := readJSON(r, &in); err != nil || len(in.Password) < 6 {
		writeJSON(w, 400, map[string]any{"error": "请设置至少 6 位的访问密码"})
		return
	}
	if in.LowBalance <= 0 {
		in.LowBalance = 20
	}
	err := s.cfg.update(func(c *Config) {
		c.SetupDone = true
		c.AccessPassHash = hashAccessPassword(in.Password)
		c.QQEmail = in.QQEmail
		c.QQAuthCode = in.QQAuthCode
		c.MailTo = in.MailTo
		c.LowBalanceYuan = in.LowBalance
	})
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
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
	if !checkAccessPassword(in.Password, cfg.AccessPassHash) {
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
		writeJSON(w, 500, map[string]any{"error": err.Error()})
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
	if len(in.Phone) != 11 || in.Phone[0] != '1' {
		writeJSON(w, 400, map[string]any{"error": "请输入正确的 11 位手机号"})
		return
	}
	codeKey, bt, err := s.client.SendSMSCodeNative(in.Phone)
	if err != nil {
		writeJSON(w, 502, map[string]any{"error": err.Error()})
		return
	}
	s.mu.Lock()
	s.smsKeys[in.Phone] = [2]string{codeKey, bt}
	s.mu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Phone string   `json:"phone"`
		Code  string   `json:"code"`
		Risk  *RiskObj `json:"risk"`
	}
	_ = readJSON(r, &in)
	if in.Code == "" {
		writeJSON(w, 400, map[string]any{"error": "请输入短信验证码"})
		return
	}
	s.mu.Lock()
	kv := s.smsKeys[in.Phone]
	s.mu.Unlock()
	if kv[0] == "" {
		writeJSON(w, 400, map[string]any{"error": "请先获取验证码"})
		return
	}
	if err := s.client.LoginSMSNative(in.Phone, in.Code, kv[0], kv[1]); err != nil {
		writeJSON(w, 502, map[string]any{"error": err.Error()})
		return
	}
	// First sync right after login.
	go func() { _ = s.syncer.SyncAll() }()
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handleSync(w http.ResponseWriter, r *http.Request) {
	if err := s.syncer.SyncAll(); err != nil {
		writeJSON(w, 502, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handlePayments(w http.ResponseWriter, r *http.Request) {
	consNo := r.URL.Query().Get("consNo")
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	list, total, err := s.store.paymentsPage(consNo, page, 20)
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"list": list, "total": total, "page": page})
}

func (s *Server) handleMailTest(w http.ResponseWriter, r *http.Request) {
	sums, _ := s.syncer.summaries()
	subject, body := renderDailyMail(sums, nil)
	if err := sendQQMail(s.cfg.get(), ""+subject, body); err != nil {
		writeJSON(w, 502, map[string]any{"error": err.Error()})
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
		if !strings.Contains(rcpt, "@") {
			writeJSON(w, 400, map[string]any{"error": "收件邮箱格式不对: " + rcpt})
			return
		}
	}
	if err := s.cfg.update(func(c *Config) { c.MailTo = in.MailTo }); err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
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
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}
