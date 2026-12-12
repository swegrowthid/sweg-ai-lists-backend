package tools

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestNextTick(t *testing.T) {
	epochGrid := time.Unix(0, 0).UTC().Add(3 * DefaultSyncInterval)
	cases := []struct {
		name string
		now  time.Time
		want time.Time
	}{
		{
			"just after a grid point",
			epochGrid.Add(time.Minute),
			epochGrid.Add(DefaultSyncInterval),
		},
		{
			"exactly on a grid point",
			epochGrid,
			epochGrid.Add(DefaultSyncInterval),
		},
		{
			"one nanosecond before a grid point",
			epochGrid.Add(-time.Nanosecond),
			epochGrid,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := nextTick(tc.now, DefaultSyncInterval)
			if !got.Equal(tc.want) {
				t.Fatalf("nextTick(%v) = %v, want %v", tc.now, got, tc.want)
			}
			if diff := got.Sub(tc.now); diff <= 0 || diff > DefaultSyncInterval {
				t.Fatalf("nextTick(%v) is %v away, want (0, %v]", tc.now, diff, DefaultSyncInterval)
			}
		})
	}
}

func TestNewSchedulerWithIntervalFallback(t *testing.T) {
	svc := NewService(NewMemoryStore(), nil)
	for _, interval := range []time.Duration{0, -time.Second} {
		sched := NewSchedulerWithInterval(svc, nil, interval)
		if sched.interval != DefaultSyncInterval {
			t.Fatalf("interval(%v) = %v, want %v", interval, sched.interval, DefaultSyncInterval)
		}
	}
	custom := NewSchedulerWithInterval(svc, nil, 15*time.Minute)
	if custom.interval != 15*time.Minute {
		t.Fatalf("custom interval = %v, want 15m", custom.interval)
	}
}

func TestSchedulerRunSyncsAtStartupAndStopsWithContext(t *testing.T) {
	svc, store := newTestService(t, fixtureServer(t))
	var logBuf bytes.Buffer
	scheduler := NewScheduler(svc, slog.New(slog.NewTextHandler(&logBuf, nil)))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		scheduler.Run(ctx)
		close(done)
	}()

	deadline := time.Now().Add(5 * time.Second)
	for len(listTools(t, store)) != 10 {
		if time.Now().After(deadline) {
			t.Fatal("Run() did not store the startup sync result")
		}
		time.Sleep(10 * time.Millisecond)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run() did not stop after the context ended")
	}

	logged := logBuf.String()
	for _, field := range []string{"total=10", "inserted=10", "updated=0", "deleted=0", "unchanged=0"} {
		if !strings.Contains(logged, field) {
			t.Fatalf("log = %q, want %q", logged, field)
		}
	}
}

type countingStore struct {
	*MemoryStore
	syncs atomic.Int32
}

func (c *countingStore) Sync(ctx context.Context, tools []Tool) (SyncResult, error) {
	c.syncs.Add(1)
	return c.MemoryStore.Sync(ctx, tools)
}

func TestSchedulerRunTicksOnCustomInterval(t *testing.T) {
	store := &countingStore{MemoryStore: NewMemoryStore()}
	svc := NewServiceWithSource(store, nil, "testdata")
	scheduler := NewSchedulerWithInterval(svc, slog.New(slog.NewTextHandler(io.Discard, nil)), 25*time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		scheduler.Run(ctx)
		close(done)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for store.syncs.Load() < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("syncs = %d, want at least 2 ticks", store.syncs.Load())
		}
		time.Sleep(10 * time.Millisecond)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run() did not stop after context cancellation")
	}
}
