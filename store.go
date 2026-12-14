package main

import (
	"database/sql"
	"path/filepath"

	_ "modernc.org/sqlite"
)

type Store struct{ db *sql.DB }

type Household struct {
	ConsNo    string `json:"cons_no"`
	ConsNoDst string `json:"cons_no_dst"`
	ConsName  string `json:"cons_name"`
	ProNo     string `json:"pro_no"`
	ElecType  string `json:"elec_type"`
	OrgNo     string `json:"org_no"`
}

type Snapshot struct {
	ConsNo       string  `json:"cons_no"`
	Date         string  `json:"date"` // YYYY-MM-DD (sync date)
	Balance      float64 `json:"balance"`
	Payable      float64 `json:"payable"`
	ConsType     string  `json:"cons_type"`
	LastMonthFee float64 `json:"last_month_fee"`
	LastMonthPq  float64 `json:"last_month_pq"`
	TotalPq      float64 `json:"total_pq"` // month-to-date cumulative kWh
	UpdatedAt    string  `json:"updated_at"`
}

type Monthly struct {
	ConsNo string  `json:"cons_no"`
	YM     string  `json:"ym"` // YYYYMM
	Fee    float64 `json:"fee"`
	Pq     float64 `json:"pq"`
}

type DailyUsage struct {
	ConsNo string  `json:"cons_no"`
	Date   string  `json:"date"` // YYYY-MM-DD
	Total  float64 `json:"total"`
	Valley float64 `json:"valley"`
	Flat   float64 `json:"flat"`
	Peak   float64 `json:"peak"`
	Tip    float64 `json:"tip"`
	Source string  `json:"source"` // "api" | "accumulated"
}

type Payment struct {
	ConsNo  string  `json:"cons_no"`
	PayDate string  `json:"pay_date"`
	Amount  float64 `json:"amount"`
	Channel string  `json:"channel"`
	Raw     string  `json:"-"`
}

func openStore(dir string) (*Store, error) {
	db, err := sql.Open("sqlite", filepath.Join(dir, "sgcc.db")+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS households(
			cons_no TEXT PRIMARY KEY, cons_no_dst TEXT, cons_name TEXT,
			pro_no TEXT, elec_type TEXT, org_no TEXT, updated_at TEXT)`,
		`CREATE TABLE IF NOT EXISTS snapshots(
			cons_no TEXT, date TEXT, balance REAL, payable REAL, cons_type TEXT,
			last_month_fee REAL, last_month_pq REAL, total_pq REAL, updated_at TEXT,
			PRIMARY KEY(cons_no, date))`,
		`CREATE TABLE IF NOT EXISTS monthly(
			cons_no TEXT, ym TEXT, fee REAL, pq REAL, PRIMARY KEY(cons_no, ym))`,
		`CREATE TABLE IF NOT EXISTS daily_usage(
			cons_no TEXT, date TEXT, total REAL, valley REAL, flat REAL,
			peak REAL, tip REAL, source TEXT, PRIMARY KEY(cons_no, date))`,
		`CREATE TABLE IF NOT EXISTS payments(
			cons_no TEXT, pay_date TEXT, amount REAL, channel TEXT, raw TEXT,
			PRIMARY KEY(cons_no, pay_date, amount, channel))`,
		`CREATE TABLE IF NOT EXISTS hourly_points(
			cons_no TEXT, ts TEXT, total_pq REAL, PRIMARY KEY(cons_no, ts))`,
		`CREATE TABLE IF NOT EXISTS sync_log(
			id INTEGER PRIMARY KEY AUTOINCREMENT, ts TEXT, ok INTEGER, message TEXT)`,
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			return nil, err
		}
	}
	if err := s.migrate(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) upsertHouseholds(list []Household, ts string) error {
	for _, h := range list {
		_, err := s.db.Exec(`INSERT INTO households(cons_no,cons_no_dst,cons_name,pro_no,elec_type,org_no,updated_at) VALUES(?,?,?,?,?,?,?)
			ON CONFLICT(cons_no) DO UPDATE SET cons_no_dst=excluded.cons_no_dst,
			cons_name=excluded.cons_name, pro_no=excluded.pro_no,
			elec_type=excluded.elec_type, org_no=excluded.org_no, updated_at=excluded.updated_at`,
			h.ConsNo, h.ConsNoDst, h.ConsName, h.ProNo, h.ElecType, h.OrgNo, ts)
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) households() ([]Household, error) {
	rows, err := s.db.Query(`SELECT cons_no,cons_no_dst,cons_name,pro_no,elec_type,org_no FROM households ORDER BY cons_no`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Household{}
	for rows.Next() {
		var h Household
		if err := rows.Scan(&h.ConsNo, &h.ConsNoDst, &h.ConsName, &h.ProNo, &h.ElecType, &h.OrgNo); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *Store) upsertSnapshot(sn Snapshot) error {
	_, err := s.db.Exec(`INSERT INTO snapshots(cons_no,date,balance,payable,cons_type,last_month_fee,last_month_pq,total_pq,updated_at) VALUES(?,?,?,?,?,?,?,?,?)
		ON CONFLICT(cons_no,date) DO UPDATE SET balance=excluded.balance,
		payable=excluded.payable, cons_type=excluded.cons_type,
		last_month_fee=excluded.last_month_fee, last_month_pq=excluded.last_month_pq, total_pq=excluded.total_pq,
		updated_at=excluded.updated_at`,
		sn.ConsNo, sn.Date, sn.Balance, sn.Payable, sn.ConsType,
		sn.LastMonthFee, sn.LastMonthPq, sn.TotalPq, sn.UpdatedAt)
	return err
}

func (s *Store) latestSnapshot(consNo string) (*Snapshot, error) {
	row := s.db.QueryRow(`SELECT cons_no,date,balance,payable,cons_type,last_month_fee,last_month_pq,total_pq,updated_at
		FROM snapshots WHERE cons_no=? ORDER BY date DESC LIMIT 1`, consNo)
	var sn Snapshot
	err := row.Scan(&sn.ConsNo, &sn.Date, &sn.Balance, &sn.Payable, &sn.ConsType,
		&sn.LastMonthFee, &sn.LastMonthPq, &sn.TotalPq, &sn.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &sn, nil
}

func (s *Store) upsertMonthly(m Monthly) error {
	_, err := s.db.Exec(`INSERT INTO monthly(cons_no,ym,fee,pq) VALUES(?,?,?,?)
		ON CONFLICT(cons_no,ym) DO UPDATE SET fee=excluded.fee, pq=excluded.pq`,
		m.ConsNo, m.YM, m.Fee, m.Pq)
	return err
}

func (s *Store) monthlyList(consNo string, limit int) ([]Monthly, error) {
	rows, err := s.db.Query(`SELECT cons_no,ym,fee,pq FROM monthly WHERE cons_no=?
		ORDER BY ym DESC LIMIT ?`, consNo, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Monthly{}
	for rows.Next() {
		var m Monthly
		if err := rows.Scan(&m.ConsNo, &m.YM, &m.Fee, &m.Pq); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	// chronological for charts
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, rows.Err()
}

func (s *Store) upsertDaily(d DailyUsage) error {
	_, err := s.db.Exec(`INSERT INTO daily_usage(cons_no,date,total,valley,flat,peak,tip,source) VALUES(?,?,?,?,?,?,?,?)
		ON CONFLICT(cons_no,date) DO UPDATE SET total=excluded.total,
		valley=excluded.valley, flat=excluded.flat, peak=excluded.peak,
		tip=excluded.tip, source=excluded.source`,
		d.ConsNo, d.Date, d.Total, d.Valley, d.Flat, d.Peak, d.Tip, d.Source)
	return err
}

func (s *Store) dailyList(consNo string, limit int) ([]DailyUsage, error) {
	rows, err := s.db.Query(`SELECT cons_no,date,total,valley,flat,peak,tip,source
		FROM daily_usage WHERE cons_no=? ORDER BY date DESC LIMIT ?`, consNo, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DailyUsage{}
	for rows.Next() {
		var d DailyUsage
		if err := rows.Scan(&d.ConsNo, &d.Date, &d.Total, &d.Valley, &d.Flat, &d.Peak, &d.Tip, &d.Source); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, rows.Err()
}

func (s *Store) upsertPayments(list []Payment) error {
	for _, p := range list {
		if _, err := s.db.Exec(`INSERT OR IGNORE INTO payments(cons_no,pay_date,amount,channel,raw) VALUES(?,?,?,?,?)`,
			p.ConsNo, p.PayDate, p.Amount, p.Channel, p.Raw); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) paymentsPage(consNo string, page, size int) ([]Payment, int, error) {
	if page < 1 {
		page = 1
	}
	if page > 10000 {
		page = 10000
	}
	if size < 1 || size > 100 {
		size = 20
	}
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM payments WHERE cons_no=?`, consNo).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(`SELECT cons_no,pay_date,amount,channel FROM payments
		WHERE cons_no=? ORDER BY pay_date DESC LIMIT ? OFFSET ?`,
		consNo, size, (page-1)*size)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Payment{}
	for rows.Next() {
		var p Payment
		if err := rows.Scan(&p.ConsNo, &p.PayDate, &p.Amount, &p.Channel); err != nil {
			return nil, 0, err
		}
		out = append(out, p)
	}
	return out, total, rows.Err()
}

func (s *Store) latestPayment(consNo string) (*Payment, error) {
	row := s.db.QueryRow(`SELECT cons_no,pay_date,amount,channel FROM payments
		WHERE cons_no=? ORDER BY pay_date DESC LIMIT 1`, consNo)
	var p Payment
	err := row.Scan(&p.ConsNo, &p.PayDate, &p.Amount, &p.Channel)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Store) logSync(ts string, ok bool, msg string) {
	v := 0
	if ok {
		v = 1
	}
	_, _ = s.db.Exec(`INSERT INTO sync_log(ts,ok,message) VALUES(?,?,?)`, ts, v, sanitizeForLog(msg))
	_, _ = s.db.Exec(`DELETE FROM sync_log WHERE id NOT IN (SELECT id FROM sync_log ORDER BY id DESC LIMIT 500)`)
}

// migrate adds columns introduced after a table first shipped, so old
// data directories keep working across upgrades.
func (s *Store) migrate() error {
	cols := map[string]map[string]string{
		"households":  {"cons_no_dst": "TEXT", "cons_name": "TEXT", "pro_no": "TEXT", "elec_type": "TEXT", "org_no": "TEXT", "updated_at": "TEXT"},
		"snapshots":   {"balance": "REAL", "payable": "REAL", "cons_type": "TEXT", "last_month_fee": "REAL", "last_month_pq": "REAL", "total_pq": "REAL", "updated_at": "TEXT"},
		"monthly":     {"fee": "REAL", "pq": "REAL"},
		"daily_usage": {"total": "REAL", "valley": "REAL", "flat": "REAL", "peak": "REAL", "tip": "REAL", "source": "TEXT"},
		"payments":    {"channel": "TEXT", "raw": "TEXT"},
		"sync_log":    {"ok": "INTEGER", "message": "TEXT"},
	}
	for table, want := range cols {
		rows, err := s.db.Query("PRAGMA table_info(" + table + ")")
		if err != nil {
			return err
		}
		have := map[string]bool{}
		for rows.Next() {
			var cid int
			var name, typ string
			var notnull, pk int
			var dflt any
			if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
				rows.Close()
				return err
			}
			have[name] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for name, typ := range want {
			if !have[name] {
				if _, err := s.db.Exec("ALTER TABLE " + table + " ADD COLUMN " + name + " " + typ); err != nil {
					return err
				}
			}
		}
	}
	_, err := s.db.Exec("PRAGMA user_version=1")
	return err
}

// replaceHouseholds makes the stored set match the account's current
// bound households (unbound/switched accounts do not linger).
func (s *Store) replaceHouseholds(list []Household, ts string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("DELETE FROM households"); err != nil {
		return err
	}
	for _, h := range list {
		if _, err := tx.Exec(`INSERT INTO households(cons_no,cons_no_dst,cons_name,pro_no,elec_type,org_no,updated_at)
			VALUES(?,?,?,?,?,?,?)`, h.ConsNo, h.ConsNoDst, h.ConsName, h.ProNo, h.ElecType, h.OrgNo, ts); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) syncedOn(date string) bool {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM sync_log WHERE ts LIKE ?`, date+"%").Scan(&n)
	return err == nil && n > 0
}

// snapshotBefore returns the latest snapshot strictly before date.
func (s *Store) snapshotBefore(consNo, date string) (*Snapshot, error) {
	row := s.db.QueryRow(`SELECT cons_no,date,balance,payable,cons_type,last_month_fee,last_month_pq,total_pq,updated_at
		FROM snapshots WHERE cons_no=? AND date<? ORDER BY date DESC LIMIT 1`, consNo, date)
	var sn Snapshot
	err := row.Scan(&sn.ConsNo, &sn.Date, &sn.Balance, &sn.Payable, &sn.ConsType,
		&sn.LastMonthFee, &sn.LastMonthPq, &sn.TotalPq, &sn.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &sn, nil
}

// HourlyPoint is one cumulative-kWh observation; hourly usage is the
// diff between consecutive points (accumulated, not an official
// hourly API — the native channel has none, see report).
type HourlyPoint struct {
	ConsNo  string  `json:"cons_no"`
	TS      string  `json:"ts"` // YYYY-MM-DD HH:00
	TotalPq float64 `json:"total_pq"`
}

func (s *Store) upsertHourlyPoint(consNo, ts string, totalPq float64) error {
	_, err := s.db.Exec(`INSERT INTO hourly_points(cons_no,ts,total_pq) VALUES(?,?,?)
		ON CONFLICT(cons_no,ts) DO UPDATE SET total_pq=excluded.total_pq`, consNo, ts, totalPq)
	return err
}

func (s *Store) hourlyPoints(consNo, day string) ([]HourlyPoint, error) {
	rows, err := s.db.Query(`SELECT cons_no,ts,total_pq FROM hourly_points
		WHERE cons_no=? AND ts LIKE ? ORDER BY ts`, consNo, day+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HourlyPoint{}
	for rows.Next() {
		var hp HourlyPoint
		if err := rows.Scan(&hp.ConsNo, &hp.TS, &hp.TotalPq); err != nil {
			return nil, err
		}
		out = append(out, hp)
	}
	return out, rows.Err()
}
