package main

// Native app channel login (csc-service), reverse-engineered 2026-12-14
// by static analysis + fake-account probing. Envelope (whole-package):
//   skey = hex(SM2-C1C3C2(RSI 34 chars)) with the libnacontroller public
//          key; data = hex(SM4-ECB-PKCS7(key=RSI[:16], plaintext JSON));
//   sign = SM3(skey+data+timestampMillis); header wsgwType=android.
// Response {encryptData, respKey, timestamp}: respKey is SM2 ciphertext
// decryptable with the libnacontroller private scalar, yielding a
// 32-char hex string; encryptData is hex SM4-ECB with key=that[:16].
// Plaintext skeleton: {token, quInfo:{...}, uscInfo:{...}}.

import (
	"bytes"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tjfoc/gmsm/sm2"
	"github.com/tjfoc/gmsm/sm4"
)

func nativePublicKey() (*sm2.PublicKey, error) {
	raw, err := hex.DecodeString(nativeSM2Public)
	if err != nil || len(raw) != 65 {
		return nil, fmt.Errorf("native SM2 public key format")
	}
	return &sm2.PublicKey{Curve: sm2.P256Sm2(),
		X: new(big.Int).SetBytes(raw[1:33]),
		Y: new(big.Int).SetBytes(raw[33:65])}, nil
}

func sm4ECBEncryptHex(key string, plaintext []byte) (string, error) {
	block, err := sm4.NewCipher(sm4Key(key))
	if err != nil {
		return "", err
	}
	pad := 16 - len(plaintext)%16
	buf := make([]byte, len(plaintext)+pad)
	copy(buf, plaintext)
	for i := len(plaintext); i < len(buf); i++ {
		buf[i] = byte(pad)
	}
	out := make([]byte, len(buf))
	for i := 0; i < len(buf); i += 16 {
		block.Encrypt(out[i:i+16], buf[i:i+16])
	}
	return hex.EncodeToString(out), nil
}

func sm4ECBDecryptHex(key, hexCt string) ([]byte, error) {
	raw, err := hex.DecodeString(strings.TrimSpace(hexCt))
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || len(raw)%16 != 0 {
		return nil, fmt.Errorf("ciphertext length %d", len(raw))
	}
	block, err := sm4.NewCipher(sm4Key(key))
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(raw))
	for i := 0; i < len(raw); i += 16 {
		block.Decrypt(out[i:i+16], raw[i:i+16])
	}
	pad := int(out[len(out)-1])
	if pad < 1 || pad > 16 || pad > len(out) {
		return nil, fmt.Errorf("invalid padding")
	}
	return out[:len(out)-pad], nil
}

// nativeAPI posts one envelope to the native gateway and decrypts the
// response. Returns the inner {code,message,data:{srvrt,bizrt}} map.
func (c *Client) nativeAPI(path string, plain map[string]any, signHeaders bool) (map[string]any, error) {
	return c.nativeAPIH(path, plain, signHeaders, "")
}

// nativeAPIH: headerToken, when non-empty, is sent as header "t"
// (post-login data APIs authenticate via header t, per HeaderCommonInterceptor).
func (c *Client) nativeAPIH(path string, plain map[string]any, signHeaders bool, headerToken string) (map[string]any, error) {
	rsi := randomKey(34)
	pub, err := nativePublicKey()
	if err != nil {
		return nil, err
	}
	ct, err := sm2.Encrypt(pub, []byte(rsi), rand.Reader, sm2.C1C3C2)
	if err != nil {
		return nil, err
	}
	skey := hex.EncodeToString(ct)
	plainJSON, _ := json.Marshal(plain)
	data, err := sm4ECBEncryptHex(rsi, plainJSON)
	if err != nil {
		return nil, err
	}
	ts := time.Now().UnixMilli()
	wire, _ := json.Marshal(map[string]any{
		"client_id": "WSGW-SG1001-APP",
		"skey":      skey,
		"data":      data,
		"sign":      signData(skey + data + strconv.FormatInt(ts, 10)),
		"timestamp": ts,
	})
	req, err := http.NewRequest(http.MethodPost, nativeBaseURL+path, bytes.NewReader(wire))
	if err != nil {
		return nil, err
	}
	h := req.Header
	h.Set("Content-Type", "application/json")
	h.Set("wsgwType", "android")
	h.Set("version", "3.2.5")
	if headerToken != "" {
		h.Set("t", headerToken)
	} else {
		h.Set("t", "wsgwToken")
	}
	h.Set("UserId", "0")
	h.Set("AppGuid", c.assocID())
	h.Set("AppGuidNew", c.assocID())
	h.Set("security", "android")
	h.Set("appcode", "WSGW-SG1001-APP")
	h.Set("datacenter", "99")
	h.Set("AccessMethod", "App")
	h.Set("province", "410000")
	h.Set("deviceTokenTX", "")
	h.Set("User-Agent", "okhttp/4.9.0")
	if signHeaders {
		keys := make([]string, 0, len(plain))
		for k := range plain {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var sb strings.Builder
		for _, k := range keys {
			v, _ := json.Marshal(plain[k])
			sb.WriteString(k + string(v))
		}
		sum := md5.Sum([]byte(sb.String()))
		h.Set("timeStamp", time.Now().Format("20060102150405"))
		h.Set("md5", hex.EncodeToString(sum[:]))
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, stripURLError(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("国网服务暂时不可用（HTTP %d），请稍后再试", resp.StatusCode)
	}
	var outer map[string]any
	if err := json.Unmarshal(raw, &outer); err != nil {
		return nil, fmt.Errorf("国网服务返回异常，请稍后再试")
	}
	enc, _ := outer["encryptData"].(string)
	respKey, _ := outer["respKey"].(string)
	if enc == "" || respKey == "" {
		msg, _ := outer["message"].(string)
		if code := str(outer["code"]); code == "RK007" || code == "RK1003" {
			return nil, fmt.Errorf("国网要求安全验证，请稍等一会儿再试，或先在官方 App 登录一次")
		}
		if msg != "" {
			return nil, fmt.Errorf("国网服务返回异常：%s", msg)
		}
		return nil, fmt.Errorf("国网服务暂时不可用，请稍后再试")
	}
	keyPlain, err := nativeDecryptRespKey(respKey)
	if err != nil {
		return nil, fmt.Errorf("国网服务返回异常，请稍后再试")
	}
	dec, err := sm4ECBDecryptHex(keyPlain, enc)
	if err != nil {
		return nil, fmt.Errorf("国网服务返回异常，请稍后再试")
	}
	var out map[string]any
	if err := json.Unmarshal(dec, &out); err != nil {
		return nil, fmt.Errorf("国网服务返回异常，请稍后再试")
	}
	return out, nil
}

func nativeDecryptRespKey(respKeyHex string) (string, error) {
	ct, err := hex.DecodeString(strings.TrimSpace(respKeyHex))
	if err != nil {
		return "", err
	}
	d, ok := new(big.Int).SetString(nativeSM2Private, 16)
	if !ok {
		return "", fmt.Errorf("native SM2 private key format")
	}
	priv := &sm2.PrivateKey{PublicKey: sm2.PublicKey{Curve: sm2.P256Sm2()}, D: d}
	priv.PublicKey.X, priv.PublicKey.Y = priv.Curve.ScalarBaseMult(d.Bytes())
	plain, err := sm2.Decrypt(priv, ct, sm2.C1C3C2)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func nativeUSC(devID, devIP string) map[string]any {
	return map[string]any{
		"isEncrypt": "0", "devciceIp": devIP, "devciceId": devID,
		"tenant": "state_grid", "member": "2202",
	}
}

// nativeBiz extracts data.srvrt / data.bizrt from a decrypted response.
func nativeBiz(resp map[string]any) (rc, msg string, biz map[string]any) {
	data, _ := resp["data"].(map[string]any)
	if data == nil {
		return "", str(resp["message"]), nil
	}
	srv, _ := data["srvrt"].(map[string]any)
	biz, _ = data["bizrt"].(map[string]any)
	return str(srv["resultCode"]), str(srv["resultMessage"]), biz
}

// friendlyBizError translates gateway result codes into plain language.
func friendlyBizError(rc, msg string) error {
	switch rc {
	case "RK007", "RK1003":
		return fmt.Errorf("国网要求安全验证，请稍等一会儿再试，或先在官方 App 登录一次")
	case "0200":
		return fmt.Errorf("发送太频繁或请求被国网拦截，请等一分钟再试")
	case "2022", "4002":
		return fmt.Errorf("这个手机号看起来不对，请检查后重新输入")
	case "4003":
		return fmt.Errorf("验证码不对或已过期，请重新获取")
	}
	if msg != "" {
		return fmt.Errorf("%s", msg)
	}
	return fmt.Errorf("国网服务暂时不可用，请稍后再试")
}

// SendSMSCodeNative: c1/f01, returns codeKey and the businessType that
// worked (login must reuse it). Probing with invalid numbers showed
// businessType "silentUserLogin" is rejected with 0200 请求非法 for
// format-valid numbers, while "login"/"thirdbind" reach normal phone
// validation; so try "login" first and fall back to "thirdbind" on 0200
// (0200 means nothing was sent, so no duplicate SMS risk).
func (c *Client) SendSMSCodeNative(phone string) (string, string, error) {
	var lastErr error
	for _, bt := range []string{"login", "thirdbind"} {
		resp, err := c.nativeAPI("/emss-uia-center-front/member/c1/f01", map[string]any{
			"token": "",
			"quInfo": map[string]any{
				"account": phone, "businessType": bt, "sendType": "0",
			},
			"uscInfo": nativeUSC(c.assocID(), "127.0.0.1"),
		}, false)
		if err != nil {
			return "", "", fmt.Errorf("连不上国网服务，请检查网络后重试")
		}
		rc, msg, biz := nativeBiz(resp)
		if biz != nil && str(biz["codeKey"]) != "" {
			return str(biz["codeKey"]), bt, nil
		}
		if msg == "" {
			msg = str(resp["message"])
		}
		lastErr = friendlyBizError(rc, msg)
		if rc != "0200" {
			break
		}
	}
	return "", "", lastErr
}

// LoginSMSNative: c2/f02. On success stores the native token; data
// sync uses the same native channel (native_data.go).
func (c *Client) LoginSMSNative(phone, code, codeKey, businessType string) error {
	if businessType == "" {
		businessType = "login"
	}
	resp, err := c.nativeAPI("/emss-uia-center-front/member/c2/f02", map[string]any{
		"token": "",
		"quInfo": map[string]any{
			"account": phone, "code": code, "codeKey": codeKey,
			"businessType": businessType, "isAgree": "1",
			"optSys": "android", "pushId": c.assocID(),
		},
		"uscInfo": nativeUSC(c.assocID(), "127.0.0.1"),
	}, true)
	if err != nil {
		if containsCJK(err.Error()) {
			return err
		}
		return fmt.Errorf("连不上国网服务，请检查网络后重试")
	}
	rc, msg, biz := nativeBiz(resp)
	token := ""
	if biz != nil {
		token = str(biz["token"])
	}
	if token == "" {
		if msg == "" {
			msg = str(resp["message"])
		}
		return friendlyBizError(rc, msg)
	}
	userID := ""
	if biz != nil {
		if ui, ok := biz["userInfo"].(map[string]any); ok {
			userID = firstNonEmpty(str(ui["userId"]), str(ui["userID"]))
		}
	}
	if err := c.cfg.update(func(cfg *Config) {
		cfg.AOPToken = token
		cfg.Phone = phone
		cfg.UserID = userID
	}); err != nil {
		return fmt.Errorf("保存登录状态失败，请重试")
	}
return nil
}
