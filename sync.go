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
	if s.cfg.get().UserID == "" {
		_ = s.client.InitData()
	}
	if err := s.client.ensureAccessToken(); err != nil {
		return err
	}
	households, err := s.client.ConsList()
	if err != nil {
		return err
	}
	if len(households) == 0 {
		return fmt.Errorf("这个账号还没有绑定户号，请先在网上国网绑定")
	}
	if err := s.store.replaceHouseholds(households, now.Format("2006-01-02 15:04:05")); err != nil {
		return fmt.Errorf("保存户号失败，请重试")
	}
	var errs []string
	for _, h := range households {
		if err := s.syncHousehold(h, now); err != nil {
			errs = append(errs, humanError(err))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}

func (s *Syncer) syncHousehold(h Household, now time.Time) error {
	bal, err := s.client.Balance(h)
	if err != nil {
		return err
	}
	sn := Snapshot{
		ConsNo: h.ConsNo, Date: now.Format("2006-01-02"),
		ConsType: str(bal["consType"]), UpdatedAt: now.Format("2006-01-02 15:04:05"),
	}
	// consType "1" = prepaid balance (sumMoney); "0" = payable amount.
	sn.Balance = num(bal["sumMoney"])
	if sn.ConsType == "0" {
		sn.Payable = num(bal["sumMoney"])
		sn.Balance = 0
	}
	if bill, err := s.client.LastBill(h); err == nil && bill != nil {
		sn.LastMonthFee = firstNum(bill, "totalAmount", "elecFee", "amount")
		sn.LastMonthPq = firstNum(bill, "totalPq", "elecPq", "pq")
	} else if prev, _ := s.store.latestSnapshot(h.ConsNo); prev != nil {
		// Keep yesterday's good values instead of overwriting with 0.
		sn.LastMonthFee, sn.LastMonthPq = prev.LastMonthFee, prev.LastMonthPq
	}
	if err := s.store.upsertSnapshot(sn); err != nil {
		return err
	}
	// Backfill 12 months of monthly bills (idempotent upserts).
	for i := 0; i < 12; i++ {
		ym := now.AddDate(0, -i, 0).Format("200601")
		mb, err := s.client.MonthlyBill(h, ym)
		if err != nil {
			continue
		}
		fee := firstNum(mb, "totalAmount", "amount")
		pq := firstNum(mb, "totalPq", "pq")
		if fee == 0 && pq == 0 {
			continue
		}
		_ = s.store.upsertMonthly(Monthly{ConsNo: h.ConsNo, YM: ym, Fee: fee, Pq: pq})
	}
	// Payments: last ~1 year, paginate until count exhausted.
	end := now.Format("2006-01-02")
	bgn := now.AddDate(-1, 0, 0).Format("2006-01-02")
	for page := 1; page <= 20; page++ {
		list, count, err := s.client.PaymentsPage(h, page, bgn, end)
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
	// Daily TOU via web c24/f01: attempted, non-fatal if the
	// mini-program token is not accepted there (unverified).
	if daily, err := s.client.FetchDailyTOU(h); err == nil {
		for _, d := range daily {
			_ = s.store.upsertDaily(d)
		}
	} else {
		s.store.logSync(now.Format("2006-01-02 15:04:05"), false,
			sanitizeForLog("daily TOU: "+err.Error()))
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
	Household   Household    `json:"Household"`
	Snapshot    *Snapshot    `json:"Snapshot"`
	Monthly     []Monthly    `json:"Monthly"`
	Daily       []DailyUsage `json:"Daily"`
	LatestPay   *Payment     `json:"LatestPay"`
	YesterdayPq *float64     `json:"YesterdayPq"`
	MonthPq     float64      `json:"MonthPq"`
	YearPq      float64      `json:"YearPq"`
	ValleyPq    float64      `json:"ValleyPq"`
	PeakPq      float64      `json:"PeakPq"`
	HasTOU      bool         `json:"HasTOU"`
	LowBalance  bool         `json:"LowBalance"`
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
		yesterday := now.AddDate(0, 0, -1).Format("2006-01-02")
		for _, d := range sum.Daily {
			if d.Date == yesterday {
				v := d.Total
				sum.YesterdayPq = &v
			}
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
