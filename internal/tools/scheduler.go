package tools

import (
	"context"
	"log/slog"
	"time"
)

const DefaultSyncInterval = 24 * time.Hour

type Scheduler struct {
	svc      *Service
	log      *slog.Logger
	interval time.Duration
}

func NewScheduler(service *Service, log *slog.Logger) *Scheduler {
	return NewSchedulerWithInterval(service, log, DefaultSyncInterval)
}

func NewSchedulerWithInterval(service *Service, log *slog.Logger, interval time.Duration) *Scheduler {
	if service == nil {
		panic("tools: nil Service")
	}
	if log == nil {
		log = slog.Default()
	}
	if interval <= 0 {
		interval = DefaultSyncInterval
	}
	return &Scheduler{svc: service, log: log, interval: interval}
}

func (s *Scheduler) Run(ctx context.Context) {
	s.syncOnce(ctx)
	for {
		if ctx.Err() != nil {
			return
		}
		timer := time.NewTimer(time.Until(nextTick(time.Now(), s.interval)))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			s.syncOnce(ctx)
		}
	}
}

func (s *Scheduler) syncOnce(ctx context.Context) {
	res, err := s.svc.Sync(ctx)
	if err != nil {
		s.log.Warn("tools sync failed", "error", err)
		return
	}
	s.log.Info(
		"tools sync done",
		"total", res.Total,
		"inserted", res.Inserted,
		"updated", res.Updated,
		"deleted", res.Deleted,
		"unchanged", res.Unchanged,
	)
}

// nextTick returns the first point on the fixed interval grid strictly after
// now, measured from the Unix epoch so the schedule stays stable across restarts.
func nextTick(now time.Time, interval time.Duration) time.Time {
	next := now.Add(interval)
	remainder := next.UnixNano() % int64(interval)
	if remainder == 0 {
		return next
	}
	return next.Add(-time.Duration(remainder))
}
