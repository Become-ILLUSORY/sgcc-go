package main

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSM3KnownVector(t *testing.T) {
	// SM3("abc") standard test vector.
	want := "66c7f0f462eeedd9d1f2d46bdc10e4e24167c4875cf2f7a2297da02b8f4ba8e0"
	if got := signData("abc"); got != want {
		t.Fatalf("SM3(abc)=%s want %s", got, want)
	}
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

func TestParsePowerUserList(t *testing.T) {
	// Real shape: consNo/consName are encrypted tokens, *_dst plain;
	// sumMoney/totalPq empty in the list (values come from c16).
	biz := map[string]any{"powerUserList": []any{
		map[string]any{"consNo": "99:0123456789abcdef0123456789abcdef:02:osg-uc:xyz:001",
			"consNo_dst":   "4100000000001",
			"consName":     "99:0123456789abcdef0123456789abcdef:02:osg-uc:xyz:002",
			"consName_dst": "张三",
			"orgNo":        "4140100", "proNo": "410000", "elecTypeCode": "01", "constType": "01",
			"sumMoney": "", "totalPq": "", "isDefault": "1"},
		map[string]any{"consNo": ""},
	}}
	list := parsePowerUserList(biz)
	if len(list) != 1 || list[0].ConsNoDst != "4100000000001" || list[0].ConsName != "张三" ||
		!list[0].IsDefault || list[0].OrgNo != "4140100" || list[0].ProNo != "410000" ||
		list[0].ElecType != "01" || list[0].ConsType != "01" {
		t.Fatalf("parse powerUserList: %+v", list)
	}
	// Wrapped under userInfo.
	wrapped := map[string]any{"userInfo": biz}
	if got := parsePowerUserList(wrapped); len(got) != 1 {
		t.Fatalf("wrapped parse: %+v", got)
	}
}

func TestParsePaymentsNative(t *testing.T) {
	biz := map[string]any{"count": float64(2), "payList": []any{
		map[string]any{"payDate": "2026-12-01 10:00:00", "rcvAmt": "100.5", "payModeName": "支付宝"},
		map[string]any{"payDate": "2026-11-01", "rcvAmt": 0, "totalRepAmt": 88},
		map[string]any{"payDate": "", "rcvAmt": 1},
	}}
	list := parsePayments("001", biz)
	if len(list) != 2 || list[0].PayDate != "2026-12-01" || list[0].Amount != 100.5 ||
		list[0].Channel != "支付宝" || list[1].Amount != 88 {
		t.Fatalf("parse payments: %+v", list)
	}
}

func TestNativeBodyShapes(t *testing.T) {
	b := nativeBodyB("0101051", "410000", map[string]any{"consNo": "001"})
	if b["source"] != "SGAAP" || b["serviceCode"] != "0101051" || b["target"] != "410000" {
		t.Fatalf("body B shape: %v", b)
	}
}

func TestIndexHTMLScriptWellFormed(t *testing.T) {
	if strings.Contains(indexHTML, "` + \"` + \"") {
		t.Fatal("indexHTML contains broken nested backtick escape")
	}
	start := strings.Index(indexHTML, "<script>")
	end := strings.LastIndex(indexHTML, "</script>")
	if start < 0 || end <= start {
		t.Fatal("script block missing")
	}
	script := indexHTML[start:end]
	if strings.Count(script, "`")%2 != 0 {
		t.Fatal("script template literals unbalanced")
	}
}

// Regression: a 401 renders the access-password page inside api(); every
// caller catch must bail out on e.auth instead of overwriting that page
// (boot showed "暂时打不开" with no password input) or stacking errors on it.
func TestIndexHTMLAuthGuard(t *testing.T) {
	for _, want := range []string{
		"e.auth=true",
		"skipAuthRedirect",
		"catch(e){if(e.auth)return;$('#view')", // boot keeps password page
	} {
		if !strings.Contains(indexHTML, want) {
			t.Fatalf("indexHTML missing auth guard %q", want)
		}
	}
	// Every catch that reports an error must guard auth first; exceptions
	// are doAccess (skipAuthRedirect, wrong password is a form error) and
	// the fetch network-error catch inside api() itself.
	catches := strings.Count(indexHTML, "catch(e){")
	guards := strings.Count(indexHTML, "catch(e){if(e.auth)return;")
	if catches-guards != 2 {
		t.Fatalf("catches=%d auth-guards=%d, want exactly two unguarded (doAccess, fetch)", catches, guards)
	}
}

func TestParseDailyMonthlyNative(t *testing.T) {
	daily := parseDaily("enc", map[string]any{"sevenEleList": []any{
		map[string]any{"day": "20261214", "dayElePq": "6.75", "thisVPq": 4.84,
			"thisNPq": "0", "thisPPq": 1.91, "thisTPq": "0"},
		map[string]any{"day": ""},
	}})
	if len(daily) != 1 || daily[0].Date != "2026-12-14" || daily[0].Total != 6.75 ||
		daily[0].Valley != 4.84 || daily[0].Source != "api" {
		t.Fatalf("parse daily: %+v", daily)
	}
	monthly := parseMonthly("enc", map[string]any{"mothEleList": []any{
		map[string]any{"ym": "202611", "monthEleNum": "92", "monthEleCost": "51.2"},
		map[string]any{"month": "2026-10", "eleList": []any{
			map[string]any{"pq": "10", "amt": "5"}, map[string]any{"pq": 2, "amt": 1}}},
		map[string]any{"ym": "bad"},
	}})
	if len(monthly) != 2 || monthly[0].YM != "202611" || monthly[0].Pq != 92 ||
		monthly[1].YM != "202610" || monthly[1].Pq != 12 || monthly[1].Fee != 6 {
		t.Fatalf("parse monthly: %+v", monthly)
	}
}

func TestDailyWindowCrossMonth(t *testing.T) {
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, shanghai)
	start, end := dailyWindow(now)
	if start != "2026-11-14" || end != "2026-12-15" {
		t.Fatalf("window %s..%s", start, end)
	}
	now = time.Date(2027, 1, 5, 9, 0, 0, 0, shanghai)
	start, end = dailyWindow(now)
	if start != "2026-12-05" || end != "2027-01-05" {
		t.Fatalf("year window %s..%s", start, end)
	}
}

func TestYesterdayPq(t *testing.T) {
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, shanghai)
	// Yesterday present, total still 0 but TOU split populated.
	daily := parseDaily("enc", map[string]any{"sevenEleList": []any{
		map[string]any{"day": "20261213", "dayElePq": "5.00", "thisVPq": 1.0, "thisPPq": 4.0},
		map[string]any{"day": "20261214", "dayElePq": "0", "thisVPq": 0.65,
			"thisNPq": 2.10, "thisPPq": 3.25, "thisTPq": 0.0},
	}})
	v := yesterdayPq(daily, now)
	if v == nil || *v != 6.0 {
		t.Fatalf("yesterday = %v, want 6.0", v)
	}
	// Not yet published: all zero -> nil, not fake 0.00.
	daily = parseDaily("enc", map[string]any{"sevenEleList": []any{
		map[string]any{"day": "20261214", "dayElePq": "0"},
	}})
	if v := yesterdayPq(daily, now); v != nil {
		t.Fatalf("unpublished yesterday = %v, want nil", *v)
	}
	if v := yesterdayPq(nil, now); v != nil {
		t.Fatalf("empty yesterday = %v, want nil", *v)
	}
}

func TestRenderDailyMailValues(t *testing.T) {
	now := time.Date(2026, 12, 15, 6, 25, 0, 0, shanghai)
	monthly := []Monthly{
		{YM: "202611", Pq: 92, Fee: 51.20},
		{YM: "202612", Pq: 107.94, Fee: 0},
	}
	lm := lastMonthBill(monthly, now)
	if lm == nil || lm.Pq != 92 || lm.Fee != 51.20 {
		t.Fatalf("lastMonthBill = %+v", lm)
	}
	y := yesterdayRow([]DailyUsage{
		{Date: "2026-12-14", Total: 0, Valley: 0.65, Flat: 2.10, Peak: 3.25},
	}, now)
	if y == nil || y.Total != 6.0 {
		t.Fatalf("yesterdayRow = %+v", y)
	}
	sums := []HouseholdSummary{{
		Household:    Household{ConsName: "测试户", ConsNoDst: "4100000000001"},
		Snapshot:     &Snapshot{Balance: 89.01, ConsType: "1"},
		Yesterday:    y,
		YesterdayPq:  &y.Total,
		MonthPq:      107.94,
		MonthFeeEst:  107.94 * 51.20 / 92,
		LastMonthPq:  lm.Pq,
		LastMonthFee: lm.Fee,
		YearPq:       1751.94,
		LatestPay:    &Payment{PayDate: "2026-12-01", Amount: 100},
	}}
	subject, body := renderDailyMail(sums, nil)
	for _, want := range []string{
		"余额 ¥89.01", "昨日用电", "6.00 度",
		"谷 0.65", "平 2.10", "峰 3.25",
		"本月用电", "107.94 度", "预估电费约 ¥60.07",
		"上月用电", "92.00 度", "电费 ¥51.20",
		"今年累计", "1751.94 度", "最近交费",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("mail missing %q\n%s", want, body)
		}
	}
	for _, bad := range []string{"上期电费 ¥0.00", "昨日用电 0.00", "0.00 度 · 电费"} {
		if strings.Contains(body, bad) {
			t.Fatalf("mail contains fake zero %q", bad)
		}
	}
	if !strings.Contains(subject, "电费日报") {
		t.Fatalf("subject %q", subject)
	}
	// Low balance + payable wording.
	sums[0].LowBalance = true
	sums[0].Snapshot.Balance = 3.5
	_, body = renderDailyMail(sums, nil)
	if !strings.Contains(body, "余额偏低") {
		t.Fatal("low balance warning missing")
	}
}
