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
//   - Balance: emss-bia-balance-front/member/c16/f01, serviceCode
//     "0101143", source "app" (request construction is native in the
//     APK; shape cross-checked against the open-source hass-state-grid
//     native client). powerUserList itself carries empty
//     sumMoney/totalPq — the home-card values come from c16.
//   - Daily usage: emss-bia-bill-front/member/c11/f01 (sevenEleList,
//     dayElePq/thisVPq/thisNPq/thisPPq/thisTPq, totalPq month
//     cumulative); monthly bills: c51/f04 (list/mothEleList).
//     Both serviceCode "BCP_000026", source "app", and expect the
//     plain consNo_dst as consNo (encrypted consNo is rejected).
//   - Sensitive fields: consNo/consName are encrypted tokens
//     ("99:<hex>:02:osg-uc:...:001"); the *_dst twins are the plain
//     display values. Business B-skeleton calls pass encrypted
//     consNo + plain consNoSrc=consNo_dst (official PaymentRecordModel).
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
		pro := firstNonEmpty(str(m["proNo"]), str(m["provinceId"]), str(m["proCode"]))
		elecType := firstNonEmpty(str(m["elecType"]), str(m["constType"]), str(m["elecTypeCode"]))
		out = append(out, HouseholdInfo{
			Household: Household{
				ConsNo:    firstNonEmpty(str(m["powerUserNo"]), str(m["consNo"])),
				ConsNoDst: firstNonEmpty(str(m["consNo_dst"]), str(m["powerUserNo_dst"]), str(m["consNoDst"]), str(m["consNoSrc"])),
				// consName is an encrypted token; consName_dst is plain.
				ConsName: firstNonEmpty(str(m["consName_dst"]), plainName(str(m["consName"]))),
				ProNo:    pro,
				ElecType: elecType,
				OrgNo:    firstNonEmpty(str(m["orgNo"]), pro),
			},
			SumMoney:  num(m["sumMoney"]),
			TotalPq:   num(m["totalPq"]),
			ConsType:  dailyConsType(elecType, pro),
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

// plainName returns s unless it looks like an encrypted sensitive
// field token ("99:<hex>:02:osg-uc:...:00N").
func plainName(s string) string {
	if strings.Contains(s, ":osg-") || strings.HasPrefix(s, "99:") {
		return ""
	}
	return s
}

// dailyConsType: history endpoints want "02" for high-voltage
// (elecType 04, or 02 in Beijing 11102), else "01".
func dailyConsType(elecType, proNo string) string {
	if elecType == "04" || (elecType == "02" && proNo == "11102") {
		return "02"
	}
	return "01"
}

func checkRtnCode(biz map[string]any) error {
	code := firstNonEmpty(str(biz["rtnCode"]), str(biz["returnCode"]))
	if code != "" && code != "0" && code != "1" && code != "0000" && code != "000000" {
		msg := firstNonEmpty(str(biz["rtnMsg"]), str(biz["returnMsg"]))
		return friendlyBizError(code, msg)
	}
	return nil
}

// BalanceNative: c16/f01 home-card balance (serviceCode 0101143).
// Returns the first list element (sumMoney/totalPq/consType/...).
func (c *Client) BalanceNative(h Household) (map[string]any, error) {
	cfg := c.cfg.get()
	data := map[string]any{
		"srvCode": "", "serialNo": "", "channelCode": "0902",
		"funcCode": "A1007200", "acctId": cfg.UserID,
		"userName": "acctid01", "promotType": "1", "promotCode": "1",
		"userAccountId": cfg.UserID,
		"list": []any{map[string]any{
			"consNoSrc": firstNonEmpty(h.ConsNoDst, h.ConsNo),
			"proCode":   h.ProNo, "sceneType": h.ElecType,
			"consNo": h.ConsNo, "orgNo": h.OrgNo,
		}},
	}
	biz, err := c.nativeCall("/emss-bia-balance-front/member/c16/f01",
		map[string]any{"serviceCode": "0101143", "source": "app", "target": h.ProNo, "data": data})
	if err != nil {
		return nil, err
	}
	if err := checkRtnCode(biz); err != nil {
		return nil, err
	}
	if list := findList(biz, "list"); len(list) > 0 {
		if m, ok := list[0].(map[string]any); ok {
			return m, nil
		}
	}
	return nil, fmt.Errorf("余额查询没有返回数据")
}

// DailyNative: c11/f01 daily usage incl. valley/flat/peak/tip and
// month-to-date totalPq. History endpoints expect plain consNo_dst.
func (c *Client) DailyNative(h Household, consType, start, end string) ([]DailyUsage, float64, error) {
	src := firstNonEmpty(h.ConsNoDst, h.ConsNo)
	data := map[string]any{
		"acctId": "acctid01", "channelCode": "SGAPP",
		"consNo": src, "consNosrc": src,
		"startTime": start, "endTime": end, "consType": consType,
		"funcCode": "ALIPAY_01", "orgNo": h.OrgNo, "proCode": h.ProNo,
		"promotCode": "1", "promotType": "1", "serialNo": "", "srvCode": "",
		"userName": "acctid01",
	}
	biz, err := c.nativeCall("/emss-bia-bill-front/member/c11/f01",
		map[string]any{"serviceCode": "BCP_000026", "source": "app", "target": h.ProNo, "data": data})
	if err != nil {
		return nil, 0, err
	}
	if err := checkRtnCode(biz); err != nil {
		return nil, 0, err
	}
	return parseDaily(h.ConsNo, biz), num(biz["totalPq"]), nil
}

func parseDaily(consNo string, biz map[string]any) []DailyUsage {
	var out []DailyUsage
	for _, item := range findList(biz, "sevenEleList") {
		m, _ := item.(map[string]any)
		if m == nil {
			continue
		}
		day := str(m["day"])
		if len(day) == 8 {
			day = day[:4] + "-" + day[4:6] + "-" + day[6:]
		}
		if len(day) > 10 {
			day = day[:10]
		}
		if day == "" {
			continue
		}
		d := DailyUsage{
			ConsNo: consNo, Date: day, Total: num(m["dayElePq"]),
			Valley: num(m["thisVPq"]), Flat: num(m["thisNPq"]),
			Peak: num(m["thisPPq"]), Tip: num(m["thisTPq"]), Source: "api",
		}
		// The most recent day often arrives with dayElePq still 0
		// while the TOU split is already populated; the split sum is
		// the day total in that case (otherwise "yesterday" reads 0).
		if d.Total == 0 {
			d.Total = d.Valley + d.Flat + d.Peak + d.Tip
		}
		out = append(out, d)
	}
	return out
}

// MonthlyNative: c51/f04 settled monthly bills for one year.
func (c *Client) MonthlyNative(h Household, year int) ([]Monthly, error) {
	src := firstNonEmpty(h.ConsNoDst, h.ConsNo)
	data := map[string]any{
		"year": year, "consNo": src, "provinceCode": h.ProNo,
		"startYm": fmt.Sprintf("%d01", year), "endYm": fmt.Sprintf("%d12", year),
		"funcCode": "ALIPAY_01",
	}
	biz, err := c.nativeCall("/emss-bia-bill-front/member/c51/f04",
		map[string]any{"serviceCode": "BCP_000026", "source": "app", "target": h.ProNo, "data": data})
	if err != nil {
		return nil, err
	}
	if err := checkRtnCode(biz); err != nil {
		return nil, err
	}
	return parseMonthly(h.ConsNo, biz), nil
}

func parseMonthly(consNo string, biz map[string]any) []Monthly {
	list := findList(biz, "list")
	if list == nil {
		list = findList(biz, "mothEleList")
	}
	var out []Monthly
	for _, item := range list {
		m, _ := item.(map[string]any)
		if m == nil {
			continue
		}
		ym := strings.ReplaceAll(firstNonEmpty(str(m["ym"]), str(m["month"])), "-", "")
		if len(ym) != 6 {
			continue
		}
		pq := firstNum(m, "monthPq", "monthEleNum", "pq")
		fee := firstNum(m, "monthAmt", "monthEleCost", "amt")
		if pq == 0 || fee == 0 {
			var subPq, subFee float64
			for _, sub := range findList(m, "eleList") {
				if sm, ok := sub.(map[string]any); ok {
					subPq += num(sm["pq"])
					subFee += num(sm["amt"])
				}
			}
			if pq == 0 {
				pq = subPq
			}
			if fee == 0 {
				fee = subFee
			}
		}
		if pq == 0 && fee == 0 {
			continue
		}
		out = append(out, Monthly{ConsNo: consNo, YM: ym, Fee: fee, Pq: pq})
	}
	return out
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
