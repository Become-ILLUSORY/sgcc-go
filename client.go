package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const wechatUA = "Mozilla/5.0 (Linux; Android 13; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/116.0.0.0 Mobile Safari/537.36 XWEB/1160289 MMWEBSDK/20260902 MicroMessenger/8.0.80.3202(0x28005042) WeChat/arm64 Weixin NetType/WIFI Language/zh_CN ABI/arm64 MiniProgramEnv/android"

// Client talks to the WeChat mini-program gateway (csc-open).
// One RSI session key per client instance, like one mini-program launch.
type Client struct {
	baseURL string
	rsi     string
	http    *http.Client
	cfg     *configStore
}

func newClient(cfg *configStore) *Client {
	return &Client{
		baseURL: apiBaseURL,
		rsi:     randomKey(34),
		http:    &http.Client{Timeout: 30 * time.Second},
		cfg:     cfg,
	}
}

func (c *Client) assocID() string {
	cfg := c.cfg.get()
	if cfg.AssocID != "" {
		return cfg.AssocID
	}
	id := randomKey(32)
	_ = c.cfg.update(func(c *Config) { c.AssocID = id })
	return id
}

func (c *Client) headers(inner bool) http.Header {
	cfg := c.cfg.get()
	h := http.Header{}
	h.Set("Accept", "application/json;charset=UTF-8")
	h.Set("Content-Type", "application/json")
	h.Set("version", "1.0")
	h.Set("wsgwType", "mnpg")
	h.Set("client_id", appClientID)
	h.Set("charset", "utf-8")
	// The gateway WAF rejects non-WeChat clients (HTTP 405) without the
	// mini-program UA/Referer; mirror the WeChat webview headers.
	h.Set("User-Agent", wechatUA)
	h.Set("Referer", "https://servicewechat.com/"+appID+"/86/page-frame.html")
	if cfg.DeviceToken != "" {
		h.Set("deviceTokenTX", cfg.DeviceToken)
	}
	if !inner {
		if cfg.AOPToken != "" {
			h.Set("t", cfg.AOPToken[:len(cfg.AOPToken)/2])
		}
		if cfg.AccessToken != "" {
			h.Set("Authorization", "Bearer "+cfg.AccessToken)
		}
	}
	return h
}

// postEnvelope encrypts body, POSTs, decrypts encryptData if present.
func (c *Client) postEnvelope(path string, body map[string]any, inner bool) (map[string]any, error) {
	plain, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	env, err := buildEnvelope(c.rsi, plain)
	if err != nil {
		return nil, err
	}
	wire, _ := json.Marshal(env)
	req, err := http.NewRequest(http.MethodPost, c.baseURL+path, bytes.NewReader(wire))
	if err != nil {
		return nil, err
	}
	req.Header = c.headers(inner)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		snippet := strings.TrimSpace(string(raw))
		if len(snippet) > 200 {
			snippet = snippet[:200]
		}
		return nil, fmt.Errorf("%s: HTTP %d %s", path, resp.StatusCode, snippet)
	}
	var outer map[string]any
	if err := json.Unmarshal(raw, &outer); err != nil {
		return nil, fmt.Errorf("%s: bad JSON response", path)
	}
	if enc, ok := outer["encryptData"].(string); ok && enc != "" {
		dec, err := sm4ECBDecrypt(c.rsi, enc)
		if err != nil {
			return nil, fmt.Errorf("%s: decrypt response: %w", path, err)
		}
		var out map[string]any
		if err := json.Unmarshal(dec, &out); err != nil {
			return nil, fmt.Errorf("%s: decrypted response not JSON", path)
		}
		return out, nil
	}
	return outer, nil
}

// innerAPI = ph_httpInnerApi: client_id/client_secret merged into body,
// no t/Authorization headers. Used for login/init.
func (c *Client) innerAPI(path string, body map[string]any) (map[string]any, error) {
	merged := map[string]any{"client_id": appClientID, "client_secret": appClientSecret}
	for k, v := range body {
		merged[k] = v
	}
	return c.postEnvelope(path, merged, true)
}

// api = ph_httpApi: associd + _t (second half of AOP token) in body.
func (c *Client) api(path string, body map[string]any) (map[string]any, error) {
	cfg := c.cfg.get()
	body["associd"] = c.assocID()
	if cfg.AOPToken != "" {
		body["_t"] = cfg.AOPToken[len(cfg.AOPToken)/2:]
	} else {
		body["_t"] = ""
	}
	return c.postEnvelope(path, body, false)
}

// --- OAuth app token (authorize -> getMiniPGToken) ---

func (c *Client) refreshAccessToken() error {
	cfg := c.cfg.get()
	if cfg.AOPToken == "" {
		return fmt.Errorf("not logged in")
	}
	now := time.Now().UnixMilli()
	// authorize (GET, form-style query; response encryptData keyed by AOP token)
	q := url.Values{}
	q.Set("client_id", appClientID)
	q.Set("response_type", "code")
	q.Set("redirect_url", appRedirectURL)
	q.Set("timestamp", strconv.FormatInt(now, 10))
	q.Set("rsi", cfg.AOPToken)
	req, err := http.NewRequest(http.MethodGet, c.baseURL+"/oauth2/oauth/authorize?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	h := c.oauthHeaders(now)
	req.Header = h
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("authorize: HTTP %d", resp.StatusCode)
	}
	var outer map[string]any
	if err := json.Unmarshal(raw, &outer); err != nil {
		return fmt.Errorf("authorize: bad response")
	}
	// ph_reqsData first decrypts encryptData with the RSI session key
	// when present; the result is the {code,data} envelope below.
	if enc, ok := outer["encryptData"].(string); ok && enc != "" {
		if dec, err := sm4ECBDecrypt(c.rsi, enc); err == nil {
			var inner map[string]any
			if json.Unmarshal(dec, &inner) == nil {
				outer = inner
			}
		}
	}
	// JS decrypts authorize response with AOP_TOKEN as SM4 key seed.
	var auth map[string]any
	if enc, ok := outer["data"].(string); ok && enc != "" {
		dec, err := sm4ECBDecrypt(cfg.AOPToken, enc)
		if err != nil {
			// Some deployments return plain JSON in data.
			if jerr := json.Unmarshal([]byte(enc), &auth); jerr != nil {
				return fmt.Errorf("authorize: decrypt failed")
			}
		} else if err := json.Unmarshal(dec, &auth); err != nil {
			return fmt.Errorf("authorize: decrypted not JSON")
		}
	} else {
		auth = outer
	}
	code := ""
	if d, ok := auth["data"].(map[string]any); ok {
		if ru, ok := d["redirect_url"].(string); ok {
			if i := strings.Index(ru, "code="); i >= 0 {
				code = ru[i+5:]
			} else if i := strings.Index(ru, "code"); i >= 0 {
				code = ru[i+4:]
			}
		}
	}
	if code == "" {
		return fmt.Errorf("authorize: no code in response (code=%v message=%v; login may have expired)",
			firstNonEmpty(str(auth["code"]), str(outer["code"])),
			firstNonEmpty(str(auth["message"]), str(outer["message"])))
	}
	form := url.Values{}
	form.Set("client_id", appClientID)
	form.Set("response_type", "code")
	form.Set("client_secret", appClientSecret)
	// JS ph_getAccessToken reuses the authorize timestamp and headers
	// (including state) for getMiniPGToken.
	form.Set("timestamp", strconv.FormatInt(now, 10))
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	req2, err := http.NewRequest(http.MethodPost, c.baseURL+"/oauth2/oauth/getMiniPGToken",
		strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req2.Header = h.Clone()
	resp2, err := c.http.Do(req2)
	if err != nil {
		return err
	}
	raw2, _ := io.ReadAll(io.LimitReader(resp2.Body, 1<<20))
	resp2.Body.Close()
	var tok map[string]any
	if err := json.Unmarshal(raw2, &tok); err != nil {
		return fmt.Errorf("getMiniPGToken: bad response")
	}
	data, _ := tok["data"].(map[string]any)
	access, _ := data["access_token"].(string)
	if access == "" {
		return fmt.Errorf("getMiniPGToken: no access_token (HTTP %d code=%v message=%v)",
			resp2.StatusCode, tok["code"], tok["message"])
	}
	refresh, _ := data["refresh_token"].(string)
	expires := int64(7200)
	if v, ok := data["expiresIn"].(float64); ok && v > 0 {
		expires = int64(v)
	}
	return c.cfg.update(func(c *Config) {
		c.AccessToken = access
		if refresh != "" {
			c.RefreshToken = refresh
		}
		c.AccessExpiry = time.Now().Unix() + expires - 120
	})
}

// oauthHeaders mirrors ph_getAccessToken's headers. Note the state
// encryption key is client_secret (encryptBodyData(key, data) in the
// JS), not the RSI session key.
func (c *Client) oauthHeaders(now int64) http.Header {
	h := http.Header{}
	h.Set("content-type", "application/x-www-form-urlencoded")
	h.Set("state", mustSM4(appClientSecret,
		c.assocID()+signData(appClientID+strconv.FormatInt(now, 10))))
	h.Set("v", "2.0.0")
	h.Set("wsgwType", "mnpg")
	// Same WAF as the business gateway: needs WeChat UA/Referer.
	h.Set("User-Agent", wechatUA)
	h.Set("Referer", "https://servicewechat.com/"+appID+"/86/page-frame.html")
	return h
}

func mustSM4(rsi, plain string) string {
	s, err := sm4ECBEncrypt(rsi, []byte(plain))
	if err != nil {
		return ""
	}
	return s
}

func (c *Client) ensureAccessToken() error {
	cfg := c.cfg.get()
	if cfg.AccessToken != "" && time.Now().Unix() < cfg.AccessExpiry {
		return nil
	}
	return c.refreshAccessToken()
}

// --- Login ---

type RiskObj struct {
	ComplexSliderRet  any    `json:"complexSliderRet"`
	ComplexSliderType string `json:"complexSliderType"`
	Ticket            string `json:"ticket"`
}

// SendSMSCode: arg/020340086, returns codeKey.
func (c *Client) SendSMSCode(phone string) (string, error) {
	resp, err := c.innerAPI("/osg-open-uc0001/member/arg/020340086", map[string]any{
		"uscInfo": map[string]any{"member": appChannelCode, "tenant": "state_grid"},
		"quInfo": map[string]any{
			"account": phone, "accountType": appAccountType,
			"businessType": "thirdbind", "sendType": "0",
		},
	})
	if err != nil {
		return "", err
	}
	if rc := resultCode(resp); rc != "0000" {
		return "", fmt.Errorf("send SMS failed: %s %s", rc, resultMessage(resp))
	}
	biz, _ := resp["bizrt"].(map[string]any)
	codeKey, _ := biz["codeKey"].(string)
	return codeKey, nil
}

// LoginSMS: c20/f06. Returns (needCaptcha, captchaKind, error).
// pidCode is the WeChat jsCode in the mini program. Verified by probing
// the live gateway with fake credentials (2026-12-14): empty pidCode ->
// 0300 参数异常; any non-empty pidCode passes parameter validation and
// reaches ticket/code verification (4003 with a fake ticket). So we send
// a persistent random pidCode.
func (c *Client) LoginSMS(phone, code, codeKey string, risk *RiskObj) (bool, string, error) {
	body := map[string]any{
		"client_id": appClientID,
		"associd":   c.assocID(),
		"uscInfo":   map[string]any{"member": appChannelCode, "tenant": "state_grid"},
		"quInfo": map[string]any{
			"code": code, "codeKey": codeKey, "pidCode": c.assocID(),
			"appCode": appChannelCode, "mobile": phone,
			"accountType": appAccountType, "token": "", "proNo": "00000",
			"addressProvince": "410000", "addressRegion": "", "addressCity": "",
		},
		"complexSliderRet": "", "complexSliderType": "", "ticket": "",
	}
	if risk != nil {
		body["complexSliderRet"] = risk.ComplexSliderRet
		body["complexSliderType"] = risk.ComplexSliderType
		body["ticket"] = risk.Ticket
	}
	resp, err := c.innerAPI("/osg-open-uc0001/member/c20/f06", body)
	if err != nil {
		return false, "", err
	}
	if codeStr(resp["code"]) == "RK007" {
		return true, "blockPuzzle", nil
	}
	if codeStr(resp["code"]) == "RK1003" {
		return true, "clickImg", nil
	}
	if rc := resultCode(resp); rc != "0000" {
		return false, "", fmt.Errorf("login failed: %s %s", rc, resultMessage(resp))
	}
	biz, _ := resp["bizrt"].(map[string]any)
	token, _ := biz["token"].(string)
	if token == "" {
		return false, "", fmt.Errorf("login response has no token")
	}
	if err := c.cfg.update(func(c *Config) {
		c.AOPToken = token
		c.Phone = phone
		c.AccessToken = ""
		c.AccessExpiry = 0
	}); err != nil {
		return false, "", err
	}
	if err := c.InitData(); err != nil {
		return false, "", err
	}
	if err := c.refreshAccessToken(); err != nil {
		return false, "", fmt.Errorf("login ok but OAuth token failed: %w", err)
	}
	return false, "", nil
}

// InitData: c20/f05 -> bizrt.userInfo (userId, openId).
func (c *Client) InitData() error {
	cfg := c.cfg.get()
	resp, err := c.innerAPI("/osg-open-uc0001/member/c20/f05", map[string]any{
		"client_id":   appClientID,
		"associd":     c.assocID(),
		"token":       cfg.AOPToken,
		"pidCode":     "",
		"accountType": appAccountType,
		"version":     "1",
		"uscInfo": map[string]any{
			"tenant": "state_grid", "member": appChannelCode,
			"devciceId": "", "devciceIp": "",
		},
	})
	if err != nil {
		return err
	}
	if rc := resultCode(resp); rc != "0000" {
		return fmt.Errorf("initData failed: %s %s (login expired?)", rc, resultMessage(resp))
	}
	biz, _ := resp["bizrt"].(map[string]any)
	ui, _ := biz["userInfo"].(map[string]any)
	return c.cfg.update(func(c *Config) {
		if v, ok := ui["userId"].(string); ok {
			c.UserID = v
		}
		if v, ok := ui["openId"].(string); ok {
			c.OpenID = v
		}
	})
}

// --- Business APIs ---

func (c *Client) ConsList() ([]Household, error) {
	cfg := c.cfg.get()
	resp, err := c.api("/osg-open-uc0001/member/arg/020340033", map[string]any{
		"quInfo":  map[string]any{"userId": cfg.UserID},
		"uscInfo": map[string]any{"member": appChannelCode, "tenant": "state_grid"},
		"token":   cfg.AOPToken,
	})
	if err != nil {
		return nil, err
	}
	data, _ := resp["data"].(map[string]any)
	if data == nil {
		data = resp
	}
	biz, _ := data["bizrt"].(map[string]any)
	list, _ := biz["powerUserList"].([]any)
	var out []Household
	for _, item := range list {
		m, _ := item.(map[string]any)
		elec := str(m["elecTypeCode"])
		// Same filter as mini program index page.
		if elec != "01" && !(elec == "03" && str(m["consSortCode"]) != "01") {
			continue
		}
		out = append(out, Household{
			ConsNo: str(m["consNo"]), ConsNoDst: str(m["consNo_dst"]),
			ConsName: firstNonEmpty(str(m["consName"]), str(m["consName_dst"])),
			ProNo:    str(m["proNo"]), ElecType: elec,
			OrgNo: firstNonEmpty(str(m["orgNo"]), str(m["proNo"])),
		})
	}
	return out, nil
}

func (c *Client) Balance(h Household) (map[string]any, error) {
	cfg := c.cfg.get()
	resp, err := c.api("/osg-open-bc0001/member/c05/f01", map[string]any{
		"serviceCode": "0101798", "source": "app", "target": h.ProNo,
		"data": map[string]any{
			"srvCode": "", "serialNo": "", "channelCode": "", "funcCode": "1",
			"acctId": cfg.UserID, "userName": h.ConsName,
			"promotType": "", "promotCode": "", "userAccountId": cfg.UserID,
			"list": []any{map[string]any{
				"proCode": h.ProNo, "sceneType": "", "consNo": h.ConsNo,
				"orgNo": h.ProNo, "consNoSrc": h.ConsNoDst,
			}},
		},
	})
	if err != nil {
		return nil, err
	}
	data, _ := resp["data"].(map[string]any)
	list, _ := data["list"].([]any)
	if len(list) == 0 {
		return nil, fmt.Errorf("balance: empty list (code=%v)", resp["code"])
	}
	m, _ := list[0].(map[string]any)
	return m, nil
}

func (c *Client) LastBill(h Household) (map[string]any, error) {
	cfg := c.cfg.get()
	resp, err := c.api("/osg-open-bc0001/member/arg/020070089", map[string]any{
		"serviceCode": "0101798", "source": "app", "target": h.ProNo,
		"data": map[string]any{
			"srvCode": "", "serialNo": "", "channelCode": "", "funcCode": "1",
			"acctId": cfg.UserID, "userName": h.ConsName,
			"promotType": "", "promotCode": "", "userAccountId": cfg.UserID,
			"consNo": h.ConsNo, "provinceCode": h.ProNo,
		},
	})
	if err != nil {
		return nil, err
	}
	data, _ := resp["data"].(map[string]any)
	return data, nil
}

// MonthlyBill: osg-bc0001/member/c31/f01 -> arg/010070001 (paramsFlag 2).
func (c *Client) MonthlyBill(h Household, ym string) (map[string]any, error) {
	resp, err := c.api("/osg-open-bc0001/member/arg/010070001", map[string]any{
		"data": map[string]any{
			"serialNo":    time.Now().UnixMilli(),
			"srvCode":     "emss-bia-bill-front/member/c31/f01",
			"channelCode": appChannelCode, "funcCode": "11",
			"acctId": "manager", "userName": "111",
			"promotType": "1", "promotCode": "1",
			"endDate": ym, "bgnDate": ym, "consNo": h.ConsNo,
			"userAccountId": "123", "provinceCode": h.ProNo,
		},
		"serviceCode": "BCP_00026", "searchType": "0",
		"source": "manager", "target": h.ProNo,
		"timestamp": time.Now().UnixMilli(),
	})
	if err != nil {
		return nil, err
	}
	if data, ok := resp["data"].(map[string]any); ok && len(data) > 0 {
		return data, nil
	}
	return resp, nil
}

// PaymentsPage: osg-bc0001/member/c12/f01 -> c03/f12 (paramsFlag 2).
func (c *Client) PaymentsPage(h Household, page int, bgn, end string) ([]Payment, int, error) {
	// paramsFlag=2 in the JS wrapper means params content is the body as-is.
	resp, err := c.api("/osg-open-bc0001/member/c03/f12", map[string]any{
		"data": map[string]any{
			"promotCode": "1", "endPayDate": end, "proCode": h.ProNo,
			"bgnPayDate": bgn, "promotType": "1", "funcCode": "A10072300",
			"acctId": "acctid01", "userName": "WSGW35017b7fa41d6f36ede2",
			"consNo": h.ConsNo, "serialNo": "", "srvCode": "123",
			"number": "20", "orgNo": h.OrgNo, "page": page,
			"channelCode": "SGAPP",
		},
		"serviceCode": "0101798", "source": "app", "target": h.ProNo,
		"timestamp": time.Now().UnixMilli(),
	})
	if err != nil {
		return nil, 0, err
	}
	// Response shape from JS: {count, pageNo, recordNum, payList:[...]}
	// possibly nested under data.
	root := resp
	if d, ok := resp["data"].(map[string]any); ok {
		if _, has := d["payList"]; has {
			root = d
		}
	}
	count := int(num(root["count"]))
	list, _ := root["payList"].([]any)
	var out []Payment
	for _, item := range list {
		m, _ := item.(map[string]any)
		raw, _ := json.Marshal(m)
		amt := num(m["rcvAmt"])
		if amt == 0 {
			amt = num(m["totalRepAmt"])
		}
		if amt == 0 {
			amt = num(m["repAmt"])
		}
		out = append(out, Payment{
			ConsNo:  h.ConsNo,
			PayDate: firstNonEmpty(str(m["payDate"]), str(m["rcvDate"]), str(m["date"])),
			Amount:  amt,
			Channel: firstNonEmpty(str(m["channelName"]), str(m["payChannel"]), str(m["channelCode"])),
			Raw:     string(raw),
		})
	}
	return out, count, nil
}

// --- small helpers ---

func resultCode(resp map[string]any) string {
	if srv, ok := resp["srvrt"].(map[string]any); ok {
		return str(srv["resultCode"])
	}
	if d, ok := resp["data"].(map[string]any); ok {
		if srv, ok := d["srvrt"].(map[string]any); ok {
			return str(srv["resultCode"])
		}
	}
	return ""
}

func resultMessage(resp map[string]any) string {
	if srv, ok := resp["srvrt"].(map[string]any); ok {
		return str(srv["resultMessage"])
	}
	return str(resp["message"])
}

func codeStr(v any) string { return str(v) }

func str(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case nil:
		return ""
	default:
		return fmt.Sprint(t)
	}
}

func num(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f
	default:
		return 0
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
