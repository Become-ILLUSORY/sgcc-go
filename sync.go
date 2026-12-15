package main

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

var shanghai = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}()

type Syncer struct {
	cfg    *configStore
	store  *Store
	client *Client
	mu     sync.Mutex
}

func (s *Syncer) SyncAll() error {
	if !s.mu.TryLock() {
		return fmt.Errorf("正在同步中，请稍等")
	}
	defer s.mu.Unlock()
	now := time.Now().In(shanghai)
	ts := now.Format("2006-01-02 15:04:05")
	err := s.syncAll(now)
	s.store.logSync(ts, err == nil, sanitizeForLog(errString(err)))
	return err
}

func errString(err error) string {
	if err == nil {
		return "ok"
	}
	return err.Error()
}

func (s *Syncer) syncAll(now time.Time) error {
	if s.cfg.get().AOPToken == "" {
		return fmt.Errorf("还没有登录国网账号，请先登录")
	}
	infos, err := s.client.ConsListNative()
	if err != nil {
		return err
	}
	if len(infos) == 0 {
		return fmt.Errorf("这个账号还没有绑定户号，请先在网上国网绑定")
	}
	households := make([]Household, 0, len(infos))
	for _, in := range infos {
		households = append(households, in.Household)
	}
	if err := s.store.replaceHouseholds(households, now.Format("2006-01-02 15:04:05")); err != nil {
		return fmt.Errorf("保存户号失败，请重试")
	}
	var errs []string
	for _, in := range infos {
		if err := s.syncHousehold(in, now); err != nil {
			errs = append(errs, humanError(err))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}

// syncHousehold: balance/month kWh come from the household list
// (sumMoney/totalPq), refreshed by c16/f01 when it answers; payable
// from c20/f01; payments from c12/f01. Daily/monthly/yearly usage is
// accumulated locally from totalPq (month-to-date cumulative) diffs —
// the native channel has no daily/hourly/TOU API (DexSQL evidence),
// so accumulated values are labelled source="accumulated", never
// presented as official valley/peak data.
func (s *Syncer) syncHousehold(in HouseholdInfo, now time.Time) error {
	h := in.Household
	sumMoney, totalPq := in.SumMoney, in.TotalPq
	consType := "" // snapshot consType ("1" prepaid / "0" payable) from c16
	var balErr error
	if bal, err := s.client.BalanceNative(h); err == nil && bal != nil {
		sumMoney = num(bal["sumMoney"])
		if v := num(bal["totalPq"]); v != 0 {
			totalPq = v
		}
		consType = str(bal["consType"])
		if consType == "" {
			consType = "1"
		}
	} else {
		balErr = err
	}
	// Official daily usage (valley/flat/peak/tip) + month cumulative.
	dStart, dEnd := dailyWindow(now)
	daily, dailyTotal, dailyErr := s.client.DailyNative(h, in.ConsType, dStart, dEnd)
	if dailyErr == nil {
		for _, d := range daily {
			_ = s.store.upsertDaily(d)
		}
		if dailyTotal != 0 {
			totalPq = dailyTotal
		}
	}
	if balErr != nil && dailyErr != nil {
		return balErr
	}
	sn := Snapshot{
		ConsNo: h.ConsNo, Date: now.Format("2006-01-02"),
		ConsType: consType, TotalPq: totalPq,
		UpdatedAt: now.Format("2006-01-02 15:04:05"),
	}
	// consType "1" = prepaid balance; "0" = payable amount.
	sn.Balance = sumMoney
	if consType == "0" {
		sn.Payable = sumMoney
		sn.Balance = 0
	}
	if pay, err := s.client.ArrearageNative(h); err == nil && pay > 0 {
		sn.Payable = pay
	}
	if prev, _ := s.store.latestSnapshot(h.ConsNo); prev != nil {
		sn.LastMonthFee, sn.LastMonthPq = prev.LastMonthFee, prev.LastMonthPq
	}
	// Last month kWh from accumulated monthly table if present.
	lastYM := now.AddDate(0, -1, 0).Format("200601")
	if list, _ := s.store.monthlyList(h.ConsNo, 24); list != nil {
		for _, m := range list {
			if m.YM == lastYM {
				if m.Pq > 0 {
					sn.LastMonthPq = m.Pq
				}
				if m.Fee > 0 {
					sn.LastMonthFee = m.Fee
				}
			}
		}
	}
	if err := s.store.upsertSnapshot(sn); err != nil {
		return err
	}
	// Current month cumulative kWh -> monthly table (fee unknown
	// natively; keep any previously stored fee).
	curYM := now.Format("200601")
	fee := 0.0
	if list, _ := s.store.monthlyList(h.ConsNo, 24); list != nil {
		for _, m := range list {
			if m.YM == curYM {
				fee = m.Fee
			}
		}
	}
	if totalPq > 0 {
		_ = s.store.upsertMonthly(Monthly{ConsNo: h.ConsNo, YM: curYM, Fee: fee, Pq: totalPq})
	}
	// Official settled monthly bills (this year + last year).
	for _, y := range []int{now.Year(), now.Year() - 1} {
		if months, err := s.client.MonthlyNative(h, y); err == nil {
			for _, m := range months {
				_ = s.store.upsertMonthly(m)
			}
		}
	}
	// Daily usage = totalPq diff vs previous day's snapshot (same
	// month only; month rollover resets cumulative).
	if dailyErr != nil {
		if prev, _ := s.store.snapshotBefore(h.ConsNo, sn.Date); prev != nil &&
			strings.HasPrefix(prev.Date, now.Format("2006-01")) && prev.TotalPq > 0 && totalPq >= prev.TotalPq {
			_ = s.store.upsertDaily(DailyUsage{
				ConsNo: h.ConsNo, Date: sn.Date, Total: totalPq - prev.TotalPq,
				Source: "accumulated",
			})
		}
	}
	// Hourly observation point for hourly diff chart.
	_ = s.store.upsertHourlyPoint(h.ConsNo, now.Format("2006-01-02 15:00"), totalPq)
	// Payments: last ~1 year, paginate until count exhausted.
	end := now.Format("2006-01-02")
	bgn := now.AddDate(-1, 0, 0).Format("2006-01-02")
	for page := 1; page <= 20; page++ {
		list, count, err := s.client.PaymentsNativePage(h, page, bgn, end)
		if err != nil {
			if page == 1 {
				return err
			}
			break
		}
		_ = s.store.upsertPayments(list)
		if len(list) == 0 || (count > 0 && page*20 >= count) {
			break
		}
	}
	return nil
}

func firstNum(m map[string]any, keys ...string) float64 {
	for _, k := range keys {
		if v := num(m[k]); v != 0 {
			return v
		}
	}
	return 0
}

// HouseholdSummary is what UI + mail render.
type HouseholdSummary struct {
	Household    Household     `json:"Household"`
	Snapshot     *Snapshot     `json:"Snapshot"`
	Monthly      []Monthly     `json:"Monthly"`
	Daily        []DailyUsage  `json:"Daily"`
	Hourly       []HourlyPoint `json:"Hourly"`
	Yearly       []Monthly     `json:"Yearly"` // YM holds YYYY
	LatestPay    *Payment      `json:"LatestPay"`
	YesterdayPq  *float64      `json:"YesterdayPq"`
	Yesterday    *DailyUsage   `json:"Yesterday"`
	LastMonthPq  float64       `json:"LastMonthPq"`
	LastMonthFee float64       `json:"LastMonthFee"`
	MonthFeeEst  float64       `json:"MonthFeeEst"`
	MonthPq      float64       `json:"MonthPq"`
	YearPq       float64       `json:"YearPq"`
	ValleyPq     float64       `json:"ValleyPq"`
	PeakPq       float64       `json:"PeakPq"`
	HasTOU       bool          `json:"HasTOU"`
	LowBalance   bool          `json:"LowBalance"`
}

func (s *Syncer) summaries() ([]HouseholdSummary, error) {
	households, err := s.store.households()
	if err != nil {
		return nil, err
	}
	cfg := s.cfg.get()
	now := time.Now().In(shanghai)
	out := []HouseholdSummary{}
	for _, h := range households {
		sum := HouseholdSummary{Household: h}
		sum.Snapshot, _ = s.store.latestSnapshot(h.ConsNo)
		sum.Monthly, _ = s.store.monthlyList(h.ConsNo, 12)
		if sum.Monthly == nil {
			sum.Monthly = []Monthly{}
		}
		sum.Daily, _ = s.store.dailyList(h.ConsNo, 62)
		if sum.Daily == nil {
			sum.Daily = []DailyUsage{}
		}
		sum.Hourly, _ = s.store.hourlyPoints(h.ConsNo, now.Format("2006-01-02"))
		if sum.Hourly == nil {
			sum.Hourly = []HourlyPoint{}
		}
		// Yearly totals from accumulated monthly rows (all years kept).
		if all, _ := s.store.monthlyList(h.ConsNo, 120); all != nil {
			byYear := map[string]*Monthly{}
			var years []string
			for _, m := range all {
				y := m.YM[:4]
				if byYear[y] == nil {
					byYear[y] = &Monthly{ConsNo: h.ConsNo, YM: y}
					years = append(years, y)
				}
				byYear[y].Pq += m.Pq
				byYear[y].Fee += m.Fee
			}
			for _, y := range years {
				sum.Yearly = append(sum.Yearly, *byYear[y])
			}
		}
		if sum.Yearly == nil {
			sum.Yearly = []Monthly{}
		}
		sum.LatestPay, _ = s.store.latestPayment(h.ConsNo)
		curYM := now.Format("200601")
		year := now.Format("2006")
		for _, m := range sum.Monthly {
			if m.YM == curYM {
				sum.MonthPq = m.Pq
			}
			if strings.HasPrefix(m.YM, year) {
				sum.YearPq += m.Pq
			}
		}
		sum.YesterdayPq = yesterdayPq(sum.Daily, now)
		sum.Yesterday = yesterdayRow(sum.Daily, now)
		if lm := lastMonthBill(sum.Monthly, now); lm != nil {
			sum.LastMonthPq, sum.LastMonthFee = lm.Pq, lm.Fee
		} else if sum.Snapshot != nil {
			sum.LastMonthPq, sum.LastMonthFee = sum.Snapshot.LastMonthPq, sum.Snapshot.LastMonthFee
		}
		if sum.LastMonthPq > 0 && sum.LastMonthFee > 0 && sum.MonthPq > 0 {
			sum.MonthFeeEst = sum.MonthPq * sum.LastMonthFee / sum.LastMonthPq
		}
		for _, d := range sum.Daily {
			if strings.HasPrefix(d.Date, now.Format("2006-01")) {
				sum.ValleyPq += d.Valley
				sum.PeakPq += d.Peak
				if d.Source == "api" {
					sum.HasTOU = true
				}
			}
		}
		if sum.Snapshot != nil {
			if sum.Snapshot.Payable > 0 {
				sum.LowBalance = true
			} else if sum.Snapshot.ConsType == "1" && sum.Snapshot.Balance < cfg.LowBalanceYuan {
				sum.LowBalance = true
			}
		}
		out = append(out, sum)
	}
	return out, nil
}

// dailyWindow is the c11/f01 query window: the last 32 days including
// today, so yesterday is always inside even across month/year bounds.
func dailyWindow(now time.Time) (start, end string) {
	return now.AddDate(0, 0, -31).Format("2006-01-02"), now.Format("2006-01-02")
}

// yesterdayPq picks yesterday's row from the daily list. A row whose
// total and TOU split are both 0 means the meter data has not been
// published yet; report nil (UI shows --) instead of a fake 0.00.
func yesterdayPq(daily []DailyUsage, now time.Time) *float64 {
	if row := yesterdayRow(daily, now); row != nil {
		return &row.Total
	}
	return nil
}

// yesterdayRow returns yesterday's daily row with Total filled from
// the TOU split when dayElePq is still 0; nil when unpublished.
func yesterdayRow(daily []DailyUsage, now time.Time) *DailyUsage {
	yesterday := now.AddDate(0, 0, -1).Format("2006-01-02")
	for _, d := range daily {
		if d.Date != yesterday {
			continue
		}
		if d.Total == 0 {
			d.Total = d.Valley + d.Flat + d.Peak + d.Tip
		}
		if d.Total == 0 {
			return nil
		}
		row := d
		return &row
	}
	return nil
}

// lastMonthBill picks last month's settled bill from the monthly list.
func lastMonthBill(monthly []Monthly, now time.Time) *Monthly {
	lastYM := now.AddDate(0, -1, 0).Format("200601")
	for _, m := range monthly {
		if m.YM == lastYM && (m.Pq > 0 || m.Fee > 0) {
			row := m
			return &row
		}
	}
	return nil
}
