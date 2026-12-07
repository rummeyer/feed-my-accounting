package web

import (
	"log"
	"time"

	"feed-my-accounting/internal/archive"
	"feed-my-accounting/internal/config"
	"feed-my-accounting/internal/jobs"
	"feed-my-accounting/internal/ledger"
	"feed-my-accounting/internal/logins"
	"feed-my-accounting/internal/notify"
	"feed-my-accounting/internal/paperless"
)

// scheduler starts each enabled schedule entry's job when its time comes. A job due while
// another runs is tried again every minute, for half an hour.
func (s *server) scheduler() {
	pending := map[string]time.Time{} // job → when it fell due
	for {
		now := time.Now()
		time.Sleep(now.Truncate(time.Minute).Add(time.Minute).Sub(now) + time.Second)
		now = time.Now().Truncate(time.Minute)
		cfg, err := s.config()
		if err != nil {
			log.Printf("schedule: %v", err)
			continue
		}
		// Receipts waiting for Paperless, every ten minutes: the NAS may be on by now.
		if cfg.Paperless.Enabled && now.Minute()%10 == 0 {
			go paperless.FlushPaperless(cfg)
		}
		// The storage tried once a day, before the morning's runs: a login it wants anew shown
		// on the page before a run finds it.
		if now.Hour() == 6 && now.Minute() == 45 {
			go ledger.CheckStorage(cfg)
		}
		// Copies waiting for the storage, every hour: its login may be renewed by now.
		if now.Minute() == 30 && archive.Waiting(cfg.Dir) > 0 {
			go archive.FlushArchive(cfg)
		}
		// On the closing day, the month before looked over: what it still waits for, told.
		if n := cfg.Notify; n.ClosingOn() && notify.NotifyOn(cfg) && now.Day() == n.EffectiveClosingDay() && now.Hour() == 9 && now.Minute() == 0 {
			go s.remind(cfg, now)
		}
		for _, entry := range cfg.Schedule {
			if !entry.Enabled {
				continue
			}
			spec, err := jobs.ScheduleSpec(cfg, entry.Cron)
			if err != nil {
				log.Printf("schedule: %v", err)
				continue
			}
			if spec.Matches(now) {
				// sevDesk's alone, DATEV chosen: skipped, said so, no failure pushed.
				if jobs.Hidden(cfg, entry.Job) {
					log.Printf("schedule: %s skipped: %v", entry.Job, config.ErrInvoicesOff)
					continue
				}
				// A login the gate holds back is skipped, not started to fail.
				if site, gated := jobs.GatedJobs[entry.Job]; gated {
					if err := logins.LoginGate(cfg, site, now); err != nil {
						log.Printf("schedule: %s skipped: %v", entry.Job, err)
						continue
					}
				}
				pending[entry.Job] = now
			}
		}
		for job, due := range pending {
			if now.Sub(due) > 30*time.Minute {
				log.Printf("schedule: %s due at %s never got its turn", job, due.Format("15:04"))
				delete(pending, job)
				continue
			}
			sj, ok := jobs.ScheduledJobs[job]
			if !ok {
				delete(pending, job)
				continue
			}
			name := jobs.ScheduledJobs[job].Title
			run := func() ([]jobs.File, error) {
				files, err := sj.Run(cfg)
				if err != nil {
					notify.PushLogged(cfg, name+" fehlgeschlagen", err.Error())
				}
				return files, err
			}
			if _, err := s.jobs.Start(job, name+" · Zeitplan", run); err == nil {
				delete(pending, job)
			}
		}
	}
}
