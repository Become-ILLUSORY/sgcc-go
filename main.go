package main

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

func main() {
	log.SetFlags(log.LstdFlags)
	dataDir := os.Getenv("SGCC_DATA_DIR")
	if dataDir == "" {
		dataDir = "./data"
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		log.Fatal(err)
	}
	abs, _ := filepath.Abs(dataDir)
	cfg, err := openConfig(dataDir)
	if err != nil {
		log.Fatal(err)
	}
	store, err := openStore(dataDir)
	if err != nil {
		log.Fatal(err)
	}
	client := newClient(cfg)
	if os.Getenv("SGCC_PROBE") == "1" {
		// Envelope self-check with an obviously fake account number.
		// A business error means the envelope was accepted; a gateway/
		// decrypt error means our envelope is wrong. No real SMS is sent
		// to 00000000000.
		_, _, err := client.SendSMSCodeNative("00000000000")
		log.Printf("probe result: %v", err)
		return
	}
	syncer := &Syncer{cfg: cfg, store: store, client: client}
	server := newServer(cfg, store, syncer, client)

	go scheduler(cfg, syncer)

	addr := os.Getenv("SGCC_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	log.Printf("sgcc-go listening on %s, data dir %s", addr, abs)
	srv := &http.Server{Addr: addr, Handler: server.routes(),
		ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second}
	log.Fatal(srv.ListenAndServe())
}

// scheduler runs sync + daily mail at 06:25 Asia/Shanghai.
// Failures (including expired login) still send an alert mail —
// never silent.
func scheduler(cfg *configStore, syncer *Syncer) {
	// Catch up if the host was off at 06:25 today and no sync ran yet.
	if cfg.get().SetupDone && cfg.get().AOPToken != "" {
		now := time.Now().In(shanghai)
		today625 := time.Date(now.Year(), now.Month(), now.Day(), 6, 25, 0, 0, shanghai)
		if now.After(today625) && !syncer.store.syncedOn(now.Format("2006-01-02")) {
			log.Printf("catching up missed daily sync")
			runDaily(cfg, syncer)
		}
	}
	for {
		now := time.Now().In(shanghai)
		next := time.Date(now.Year(), now.Month(), now.Day(), 6, 25, 0, 0, shanghai)
		if !next.After(now) {
			next = next.AddDate(0, 0, 1)
		}
		log.Printf("next daily sync at %s Asia/Shanghai", next.Format("2006-01-02 15:04"))
		time.Sleep(time.Until(next))
		if !cfg.get().SetupDone {
			continue
		}
		runDaily(cfg, syncer)
	}
}

func runDaily(cfg *configStore, syncer *Syncer) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("daily sync panic recovered: %v", r)
		}
	}()
	syncErr := syncer.SyncAll()
	if syncErr != nil {
		log.Printf("daily sync failed: %s", sanitizeForLog(syncErr.Error()))
	}
	sums, _ := syncer.summaries()
	subject, body := renderDailyMail(sums, syncErr)
	if err := sendQQMail(cfg.get(), subject, body); err != nil {
		log.Printf("daily mail failed: %s", sanitizeForLog(err.Error()))
		syncer.store.logSync(time.Now().In(shanghai).Format("2006-01-02 15:04:05"),
			false, "daily mail failed: "+err.Error())
	}
}
