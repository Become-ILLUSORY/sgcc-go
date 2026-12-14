package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Daily time-of-use usage (valley/flat/peak/tip) is NOT present in the
// provided mini-program packages (verified: no dayElePq/thisVPq/etc).
// It is confirmed (public script analysis, params only) via the 95598
// web endpoint POST https://www.95598.cn/api/osg-web0004/member/c24/f01
// with the same envelope family. Whether a mini-program login token is
// accepted by that web endpoint is UNVERIFIED — this module attempts it
// during sync and failures are non-fatal and reported, never faked.

func parseDailyTOUResponse(consNo string, resp map[string]any) []DailyUsage {
	var rows []any
	for _, key := range []string{"thirtyEleList", "sevenEleList", "tableData", "list"} {
		if v, ok := resp[key].([]any); ok && len(v) > 0 {
			rows = v
			break
		}
		if d, ok := resp["data"].(map[string]any); ok {
			if v, ok := d[key].([]any); ok && len(v) > 0 {
				rows = v
				break
			}
		}
	}
	var out []DailyUsage
	for _, item := range rows {
		m, _ := item.(map[string]any)
		day := str(m["day"])
		if day == "" {
			continue
		}
		day = strings.ReplaceAll(day, "/", "-")
		out = append(out, DailyUsage{
			ConsNo: consNo, Date: day,
			Total: num(m["dayElePq"]), Valley: num(m["thisVPq"]),
			Flat: num(m["thisNPq"]), Peak: num(m["thisPPq"]),
			Tip: num(m["thisTPq"]), Source: "api",
		})
	}
	return out
}

// FetchDailyTOU attempts the web c24/f01 endpoint with the hosted
// mini-program token. 32-day window like the web UI's 近30天.
func (c *Client) FetchDailyTOU(h Household) ([]DailyUsage, error) {
	cfg := c.cfg.get()
	if cfg.AOPToken == "" {
		return nil, fmt.Errorf("not logged in")
	}
	now := time.Now().In(shanghai)
	start := now.AddDate(0, 0, -32).Format("2006-01-02")
	end := now.AddDate(0, 0, -1).Format("2006-01-02")
	consType := "01"
	if h.ElecType == "03" {
		consType = "02"
	}
	plain := map[string]any{
		"_access_token": cfg.AccessToken,
		"_t":            cfg.AOPToken[len(cfg.AOPToken)/2:],
		"_data": map[string]any{
			"params1": map[string]any{
				"serviceCode": "010103", "source": "SGAPP", "target": h.ProNo,
				"uscInfo": map[string]any{
					"member": appChannelCode, "devciceIp": "", "devciceId": "",
					"tenant": "state_grid",
				},
				"quInfo": map[string]any{"userId": cfg.UserID},
				"token":  cfg.AOPToken,
			},
			"params3": map[string]any{
				"data": map[string]any{
					"acctId": cfg.UserID, "consNo": h.ConsNoDst,
					"consType": consType, "endTime": end, "startTime": start,
					"orgNo": h.OrgNo, "queryYear": now.Year(), "proCode": h.ProNo,
					"serialNo": "", "srvCode": "", "userName": h.ConsName,
					"funcCode": "WEBALIPAY_01", "channelCode": "0902",
					"clearCache": "11", "promotCode": "1", "promotType": "1",
				},
				"serviceCode": "BCP_000026", "source": "app", "target": h.ProNo,
			},
			"params4": "010103",
		},
		"timestamp": now.UnixMilli(),
	}
	plainJSON, err := json.Marshal(plain)
	if err != nil {
		return nil, err
	}
	env, err := buildEnvelope(c.rsi, plainJSON)
	if err != nil {
		return nil, err
	}
	wire, _ := json.Marshal(env)
	req, err := http.NewRequest(http.MethodPost,
		"https://www.95598.cn/api/osg-web0004/member/c24/f01", bytes.NewReader(wire))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("t", cfg.AOPToken[:len(cfg.AOPToken)/2])
	if cfg.AccessToken != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.AccessToken)
	}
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
		return nil, fmt.Errorf("c24/f01 HTTP %d", resp.StatusCode)
	}
	var outer map[string]any
	if err := json.Unmarshal(raw, &outer); err != nil {
		return nil, fmt.Errorf("c24/f01 bad JSON")
	}
	if enc, ok := outer["encryptData"].(string); ok && enc != "" {
		dec, err := sm4ECBDecrypt(c.rsi, enc)
		if err != nil {
			return nil, fmt.Errorf("c24/f01 decrypt: %w", err)
		}
		var out map[string]any
		if err := json.Unmarshal(dec, &out); err != nil {
			return nil, fmt.Errorf("c24/f01 decrypted not JSON")
		}
		outer = out
	}
	rows := parseDailyTOUResponse(h.ConsNo, outer)
	if len(rows) == 0 {
		return nil, fmt.Errorf("c24/f01 returned no daily rows (code=%v)", outer["code"])
	}
	return rows, nil
}
