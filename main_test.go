package main

import (
	"database/sql"
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"
)

func TestSM3KnownVector(t *testing.T) {
	// SM3("abc") standard test vector.
	want := "66c7f0f462eeedd9d1f2d46bdc10e4e24167c4875cf2f7a2297da02b8f4ba8e0"
	if got := signData("abc"); got != want {
		t.Fatalf("SM3(abc)=%s want %s", got, want)
	}
}

func TestSM4RoundTrip(t *testing.T) {
	rsi := randomKey(34)
	plain := []byte(`{"quInfo":{"account":"13800000000"},"uscInfo":{"tenant":"state_grid"}}`)
	ct, err := sm4ECBEncrypt(rsi, plain)
	if err != nil {
		t.Fatal(err)
	}
	back, err := sm4ECBDecrypt(rsi, ct)
	if err != nil {
		t.Fatal(err)
	}
	if string(back) != string(plain) {
		t.Fatalf("round trip mismatch: %s", back)
	}
	// Key is first 16 bytes of RSI: same prefix => same ciphertext.
	ct2, _ := sm4ECBEncrypt(rsi[:16]+"AAAAAAAAAAAAAAAAAA", plain)
	if ct != ct2 {
		t.Fatal("SM4 key should be first 16 bytes of RSI")
	}
}

func TestEnvelopeStructure(t *testing.T) {
	rsi := randomKey(34)
	env, err := buildEnvelope(rsi, []byte(`{"a":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(env.SKey) != 262 {
		t.Fatalf("skey len=%d want 262 (04+C1C3C2 of 34-char RSI)", len(env.SKey))
	}
	if !strings.HasPrefix(env.SKey, "04") {
		t.Fatal("skey must start with 04")
	}
	if _, err := hex.DecodeString(env.SKey); err != nil {
		t.Fatal("skey not hex")
	}
	if len(env.Sign) != 64 {
		t.Fatalf("sign len=%d want 64", len(env.Sign))
	}
	want := signData(env.SKey + env.Data + itoa(env.Timestamp))
	if env.Sign != want {
		t.Fatal("sign != SM3(skey+data+timestamp)")
	}
	dec, err := sm4ECBDecrypt(rsi, env.Data)
	if err != nil || string(dec) != `{"a":1}` {
		t.Fatalf("data decrypt: %s %v", dec, err)
	}
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var b []byte
	for v > 0 {
		b = append([]byte{byte('0' + v%10)}, b...)
		v /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

func TestConfigEncryptionRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, err := openConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.update(func(c *Config) {
		c.SetupDone = true
		c.QQEmail = "a@qq.com"
		c.AOPToken = "secret-token-value"
	}); err != nil {
		t.Fatal(err)
	}
	s2, err := openConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s2.get().AOPToken != "secret-token-value" {
		t.Fatal("config round trip failed")
	}
}

func TestStoreAndMailRender(t *testing.T) {
	dir := t.TempDir()
	st, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	h := Household{ConsNo: "001", ConsNoDst: "001", ConsName: "测试户", ProNo: "16101"}
	if err := st.upsertHouseholds([]Household{h}, "2026-12-14 06:25:00"); err != nil {
		t.Fatal(err)
	}
	_ = st.upsertSnapshot(Snapshot{ConsNo: "001", Date: "2026-12-14", Balance: 8.5, ConsType: "1"})
	_ = st.upsertMonthly(Monthly{ConsNo: "001", YM: "202612", Fee: 50, Pq: 100})
	_ = st.upsertPayments([]Payment{{ConsNo: "001", PayDate: "2026-12-01", Amount: 100, Channel: "微信"}})
	cfg, _ := openConfig(dir)
	syncer := &Syncer{cfg: cfg, store: st}
	sums, err := syncer.summaries()
	if err != nil || len(sums) != 1 {
		t.Fatalf("summaries: %v %d", err, len(sums))
	}
	if !sums[0].LowBalance {
		t.Fatal("balance 8.5 < 20 should flag low")
	}
	subject, body := renderDailyMail(sums, nil)
	if !strings.Contains(subject, "提醒") || !strings.Contains(body, "余额偏低") {
		t.Fatalf("mail render missing alert: %s", subject)
	}
	list, total, err := st.paymentsPage("001", 1, 20)
	if err != nil || total != 1 || len(list) != 1 {
		t.Fatalf("payments page: %v %d", err, total)
	}
}

func TestParseDailyTOU(t *testing.T) {
	resp := map[string]any{"thirtyEleList": []any{
		map[string]any{"day": "2026-12-13", "dayElePq": "6.75", "thisVPq": 1.2,
			"thisNPq": 2.0, "thisPPq": 3.55, "thisTPq": 0.0},
	}}
	rows := parseDailyTOUResponse("001", resp)
	if len(rows) != 1 || rows[0].Total != 6.75 || rows[0].Valley != 1.2 || rows[0].Peak != 3.55 {
		t.Fatalf("parse daily TOU: %+v", rows)
	}
}

func TestParseRecipients(t *testing.T) {
	got := parseRecipients("a@qq.com, b@163.com；a@qq.com\n c@126.com")
	want := []string{"a@qq.com", "b@163.com", "c@126.com"}
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
	if len(parseRecipients("")) != 0 {
		t.Fatal("empty should parse to none")
	}
}

func TestOAuthStateKeyIsClientSecret(t *testing.T) {
	// JS: state = encryptBodyData(client_screct, AOP_RSI32 + sign),
	// encryptBodyData(key, data). Regression: key was wrongly the RSI.
	dir := t.TempDir()
	cfg, err := openConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	c := newClient(cfg)
	now := int64(1797255044000)
	h := c.oauthHeaders(now)
	dec, err := sm4ECBDecrypt(appClientSecret, h.Get("state"))
	if err != nil {
		t.Fatalf("state not decryptable with client_secret: %v", err)
	}
	want := c.assocID() + signData(appClientID+"1797255044000")
	if string(dec) != want {
		t.Fatalf("state plaintext mismatch")
	}
	if h.Get("User-Agent") == "" || h.Get("Referer") == "" {
		t.Fatal("oauth headers must carry WeChat UA/Referer (gateway WAF 405)")
	}
}


func TestNativeEnvelopeRoundTrip(t *testing.T) {
	// respKey decrypt: encrypt a 32-char hex string with the native
	// public key's counterpart is not possible (different key pair),
	// so verify SM4 hex round-trip and sign/header helpers instead.
	ct, err := sm4ECBEncryptHex("0123456789abcdef0123456789abcdef01", []byte(`{"a":1}`))
	if err != nil {
		t.Fatal(err)
	}
	pt, err := sm4ECBDecryptHex("0123456789abcdef0123456789abcdef01", ct)
	if err != nil || string(pt) != `{"a":1}` {
		t.Fatalf("pt=%s err=%v", pt, err)
	}
	if _, err := nativePublicKey(); err != nil {
		t.Fatal(err)
	}
	rc, msg, biz := nativeBiz(map[string]any{"data": map[string]any{
		"srvrt": map[string]any{"resultCode": "2022", "resultMessage": "手机号不符合规则"},
		"bizrt": nil,
	}})
	if rc != "2022" || msg == "" || biz != nil {
		t.Fatalf("rc=%s msg=%s biz=%v", rc, msg, biz)
	}
}

func TestHumanErrorAndSanitize(t *testing.T) {
	if got := humanError(ErrLoginExpired); got == "" || got == ErrLoginExpired.Error() {
		t.Fatalf("humanError expired = %q", got)
	}
	leak := "Post https://example.com/authorize?rsi=abcdef0123456789abcdef0123456789: timeout 13800000000"
	out := sanitizeForLog(leak)
	if strings.Contains(out, "rsi=") || strings.Contains(out, "13800000000") {
		t.Fatalf("sanitize leaked: %q", out)
	}
}

func TestValidPhoneEmail(t *testing.T) {
	if validPhone("1380000000a") || validPhone("23800000000") || !validPhone("13800000000") {
		t.Fatal("validPhone wrong")
	}
	if validEmail("a@") || validEmail("@qq.com") || validEmail("a@qq.com\r\nBcc: x@y.com") || !validEmail("a@qq.com") {
		t.Fatal("validEmail wrong")
	}
}

func TestStoreMigrationOldSchema(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "sgcc.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE households(cons_no TEXT PRIMARY KEY);
		CREATE TABLE payments(cons_no TEXT, pay_date TEXT, amount REAL, PRIMARY KEY(cons_no,pay_date,amount))`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.replaceHouseholds([]Household{{ConsNo: "1", ConsNoDst: "2"}}, "2026-01-01 00:00:00"); err != nil {
		t.Fatal(err)
	}
	list, err := st.households()
	if err != nil || len(list) != 1 {
		t.Fatalf("households=%v err=%v", list, err)
	}
}
