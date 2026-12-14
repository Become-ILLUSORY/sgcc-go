package main

// Native data channel (csc-service), same envelope as native login.
// Endpoint shapes from DexSQL static analysis of the official APK
// (see workspace report native-data-dex.md):
//   - Household list: emss-uia-bind-front/member/uc15/c1/f02,
//     skeleton {token,quInfo,uscInfo}; response bizrt is a
//     UserInfoEntity carrying powerUserList[] (each element already
//     has sumMoney/totalPq/consType).
//   - Payments: emss-bia-bill-front/member/c12/f01, skeleton
//     {serviceCode:"0101051",source:"SGAAP",target:proCode,data:{...}}.
//   - Arrearage: emss-bia-bill-front/member/c20/f01, serviceCode
//     "0101294", same skeleton.
//   - Balance refresh: emss-bia-balance-front/member/c16/f01 request
//     construction is native in the APK; we attempt the SGAAP skeleton
//     and fall back to powerUserList values on any failure.
// Auth: header t = native token (HeaderCommonInterceptor). Fake-token
// probing showed the gateway checks auth before body structure and
// replies "您的登录状态已失效,请重新登录" for invalid tokens on all
// of these endpoints.

import (
	"fmt"
	"strings"
)

// nativeCall posts one native data request and unwraps srvrt/bizrt,
// translating auth failure to ErrLoginExpired.
func (c *Client) nativeCall(path string, body map[string]any) (map[string]any, error) {
	cfg := c.cfg.get()
	if cfg.AOPToken == "" {
		return nil, fmt.Errorf("还没有登录国网账号，请先登录")
	}
	resp, err := c.nativeAPIH(path, body, false, cfg.AOPToken)
	if err != nil {
		return nil, fmt.Errorf("连不上国网服务，请检查网络后重试")
	}
	rc, msg, biz := nativeBiz(resp)
	top := str(resp["message"])
	if strings.Contains(top, "登录状态已失效") || strings.Contains(msg, "登录状态已失效") ||
		isLoginExpiredCode(rc) {
		return nil, ErrLoginExpired
	}
	if rc != "" && rc != "0000" {
		if msg == "" {
			msg = top
		}
		return nil, friendlyBizError(rc, msg)
	}
	if biz == nil {
		// Some endpoints put payload directly under data.
		if data, ok := resp["data"].(map[string]any); ok {
			return data, nil
		}
		return resp, nil
	}
	return biz, nil
}

func (c *Client) nativeBodyA(quInfo map[string]any) map[string]any {
	return map[string]any{
		"token":   c.cfg.get().AOPToken,
		"quInfo":  quInfo,
		"uscInfo": nativeUSC(c.assocID(), "127.0.0.1"),
	}
}

func nativeBodyB(serviceCode, target string, data map[string]any) map[string]any {
	return map[string]any{
		"serviceCode": serviceCode,
		"source":      "SGAAP",
		"target":      target,
		"data":        data,
	}
}

// HouseholdInfo is a bound household plus the balance/usage fields the
// household list already carries.
type HouseholdInfo struct {
	Household
	SumMoney  float64
	TotalPq   float64 // month-to-date cumulative kWh
	ConsType  string
	IsDefault bool
}

// ConsListNative returns all households bound to the account.
func (c *Client) ConsListNative() ([]HouseholdInfo, error) {
	cfg := c.cfg.get()
	biz, err := c.nativeCall("/emss-uia-bind-front/member/uc15/c1/f02", c.nativeBodyA(map[string]any{
		"mobile": "mobile", "provinceId": "", "powerType": "", "userId": cfg.UserID,
	}))
	if err != nil {
		return nil, err
	}
	return parsePowerUserList(biz), nil
}

// parsePowerUserList tolerates bizrt being the user entity itself or
// wrapping it under userInfo/data.
func parsePowerUserList(biz map[string]any) []HouseholdInfo {
	list := findList(biz, "powerUserList")
	var out []HouseholdInfo
	for _, item := range list {
		m, _ := item.(map[string]any)
		if m == nil || str(m["consNo"]) == "" {
			continue
		}
		pro := firstNonEmpty(str(m["proCode"]), str(m["provinceId"]), str(m["proNo"]))
		out = append(out, HouseholdInfo{
			Household: Household{
				ConsNo:    str(m["consNo"]),
				ConsNoDst: firstNonEmpty(str(m["consNo_dst"]), str(m["consNoDst"]), str(m["consNoSrc"])),
				ConsName:  firstNonEmpty(str(m["consName"]), str(m["consName_dst"])),
				ProNo:     pro,
				ElecType:  str(m["elecTypeCode"]),
				OrgNo:     firstNonEmpty(str(m["orgNo"]), pro),
			},
			SumMoney:  num(m["sumMoney"]),
			TotalPq:   num(m["totalPq"]),
			ConsType:  str(m["consType"]),
			IsDefault: str(m["isDefault"]) == "1" || str(m["isDefault"]) == "true",
		})
	}
	return out
}

func findList(m map[string]any, key string) []any {
	if m == nil {
		return nil
	}
	if list, ok := m[key].([]any); ok {
		return list
	}
	for _, sub := range []string{"userInfo", "data", "bizrt"} {
		if inner, ok := m[sub].(map[string]any); ok {
			if list := findList(inner, key); list != nil {
				return list
			}
		}
	}
	return nil
}

func (c *Client) biaData(h Household) map[string]any {
	cfg := c.cfg.get()
	return map[string]any{
		"srvCode": "", "channelCode": "", "proCode": h.ProNo,
		"funcCode": "A10000000", "acctId": cfg.UserID,
		"userName":   firstNonEmpty(cfg.Phone, h.ConsName),
		"promotType": "", "promotCode": "",
		"consNo": h.ConsNo, "consNoSrc": firstNonEmpty(h.ConsNoDst, h.ConsNo),
		"orgNo": h.OrgNo,
	}
}

// BalanceNative attempts c16/f01 refresh; caller falls back to
// household-list values on error (request shape is native in APK).
func (c *Client) BalanceNative(h Household) (map[string]any, error) {
	data := c.biaData(h)
	data["serialNo"] = c.assocID()
	data["list"] = []any{map[string]any{
		"proCode": h.ProNo, "consNo": h.ConsNo, "orgNo": h.OrgNo,
		"consNoSrc": firstNonEmpty(h.ConsNoDst, h.ConsNo),
	}}
	biz, err := c.nativeCall("/emss-bia-balance-front/member/c16/f01",
		nativeBodyB("0101798", h.ProNo, data))
	if err != nil {
		return nil, err
	}
	if list := findList(biz, "list"); len(list) > 0 {
		if m, ok := list[0].(map[string]any); ok {
			return m, nil
		}
	}
	return biz, nil
}

// ArrearageNative returns payable amount (totalAmt) if any.
func (c *Client) ArrearageNative(h Household) (float64, error) {
	data := c.biaData(h)
	data["serialNo"] = c.assocID()
	biz, err := c.nativeCall("/emss-bia-bill-front/member/c20/f01",
		nativeBodyB("0101294", h.ProNo, data))
	if err != nil {
		return 0, err
	}
	if v := num(biz["totalAmt"]); v != 0 {
		return v, nil
	}
	// amtList fallback: sum amt fields.
	var sum float64
	for _, item := range findList(biz, "amtList") {
		if m, ok := item.(map[string]any); ok {
			sum += num(m["amt"])
		}
	}
	return sum, nil
}

// PaymentsNativePage: c12/f01, one year window, 20 per page.
func (c *Client) PaymentsNativePage(h Household, page int, bgn, end string) ([]Payment, int, error) {
	data := c.biaData(h)
	data["serialNo"] = ""
	data["number"] = "20"
	data["page"] = fmt.Sprint(page)
	data["bgnPayDate"] = bgn
	data["endPayDate"] = end
	biz, err := c.nativeCall("/emss-bia-bill-front/member/c12/f01",
		nativeBodyB("0101051", h.ProNo, data))
	if err != nil {
		return nil, 0, err
	}
	return parsePayments(h.ConsNo, biz), int(num(biz["count"])), nil
}

func parsePayments(consNo string, biz map[string]any) []Payment {
	var out []Payment
	for _, item := range findList(biz, "payList") {
		m, _ := item.(map[string]any)
		if m == nil {
			continue
		}
		amt := num(m["rcvAmt"])
		if amt == 0 {
			amt = num(m["totalRepAmt"])
		}
		if amt == 0 {
			amt = num(m["repAmt"])
		}
		date := firstNonEmpty(str(m["payDate"]), str(m["rcvDate"]), str(m["date"]))
		if len(date) > 10 {
			date = date[:10]
		}
		if date == "" || amt == 0 {
			continue
		}
		out = append(out, Payment{
			ConsNo:  consNo,
			PayDate: date,
			Amount:  amt,
			Channel: firstNonEmpty(str(m["payModeName"]), str(m["channelName"]), str(m["typeName"])),
		})
	}
	return out
}
