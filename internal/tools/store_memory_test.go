package tools

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestMemoryStoreQueryMatchesEverySearchableField(t *testing.T) {
	store := NewMemoryStore()
	_, err := store.Sync(context.Background(), []Tool{
		{ID: "P-001", Name: "Alpha", WebsiteLabel: "alpha.example", Status: "Active", MinSpend: "$5"},
		{ID: "P-002", Name: "Beta", WebsiteLabel: "beta.example", Status: "Waitlist", MinSpend: "pay-as-you-go"},
		{ID: "ADE-001", Name: "Gamma", WebsiteLabel: "gamma.example", Status: "Active", AIFeatures: []string{"Autocomplete", "Agent Mode"}},
	})
	if err != nil {
		t.Fatalf("Sync() error = %v", err)
	}

	for _, tc := range []struct {
		query string
		want  string
	}{
		{"alpha", "P-001"},
		{"beta.example", "P-002"},
		{"waitlist", "P-002"},
		{"pay-as-you-go", "P-002"},
		{"autocomplete", "ADE-001"},
		{"agent mode", "ADE-001"},
		{"  ALPHA  ", "P-001"},
	} {
		got, err := store.List(context.Background(), ListFilter{Query: tc.query})
		if err != nil {
			t.Fatalf("List(%q) error = %v", tc.query, err)
		}
		if ids := idsCSV(got); len(got) != 1 || ids != tc.want {
			t.Fatalf("List(%q) ids = %s, want %s", tc.query, ids, tc.want)
		}
	}
}

func TestMemoryStoreQueryWithoutMatchIsEmpty(t *testing.T) {
	store := NewMemoryStore()
	if _, err := store.Sync(context.Background(), []Tool{{ID: "P-001", Name: "Alpha"}}); err != nil {
		t.Fatalf("Sync() error = %v", err)
	}
	got, err := store.List(context.Background(), ListFilter{Query: "zzz-not-a-tool"})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("List() = %#v, want non-nil empty slice", got)
	}
}

func TestMemoryStoreSyncReconciliationCounts(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()

	initial := []Tool{
		{ID: "P-001", Category: "providers", Name: "Alpha", TopUp: boolPtr(true), Subscribe: boolPtr(false)},
		{ID: "P-001", Category: "providers", Name: "Duplicate Ignored"},
		{ID: "CA-001", Category: "coding-agents", Name: "Beta"},
		{ID: "ADE-001", Category: "ade", Name: "Gamma", AIFeatures: []string{}},
	}
	res, err := store.Sync(ctx, initial)
	if err != nil {
		t.Fatalf("initial Sync() error = %v", err)
	}
	wantInitial := SyncResult{Total: 3, Inserted: 3}
	if res != wantInitial {
		t.Fatalf("initial Sync() = %+v, want %+v", res, wantInitial)
	}

	gamma, err := store.Get(ctx, " ade-001 ")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if gamma.AIFeatures != nil {
		t.Fatalf("empty AIFeatures = %#v, want nil", gamma.AIFeatures)
	}

	noop, err := store.Sync(ctx, []Tool{
		{ID: "P-001", Category: "providers", Name: "Alpha", TopUp: boolPtr(true), Subscribe: boolPtr(false)},
		{ID: "CA-001", Category: "coding-agents", Name: "Beta"},
		{ID: "ADE-001", Category: "ade", Name: "Gamma"},
	})
	if err != nil {
		t.Fatalf("noop Sync() error = %v", err)
	}
	wantNoop := SyncResult{Total: 3, Unchanged: 3}
	if noop != wantNoop {
		t.Fatalf("noop Sync() = %+v, want %+v", noop, wantNoop)
	}

	// P-001 stays at pos 0 unchanged; CA-001 is deleted; ADE-001 moves from pos 2
	// to pos 1 and gains features (updated); P-002 is inserted at pos 2.
	diff, err := store.Sync(ctx, []Tool{
		{ID: "P-001", Category: "providers", Name: "Alpha", TopUp: boolPtr(true), Subscribe: boolPtr(false)},
		{ID: "ADE-001", Category: "ade", Name: "Gamma", AIFeatures: []string{"Chat"}},
		{ID: "P-002", Category: "providers", Name: "Delta", TopUp: boolPtr(false), Subscribe: boolPtr(false)},
	})
	if err != nil {
		t.Fatalf("diff Sync() error = %v", err)
	}
	wantDiff := SyncResult{Total: 3, Inserted: 1, Updated: 1, Deleted: 1, Unchanged: 1}
	if diff != wantDiff {
		t.Fatalf("diff Sync() = %+v, want %+v", diff, wantDiff)
	}
	if _, err := store.Get(ctx, "CA-001"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get(deleted) error = %v, want ErrNotFound", err)
	}

	// Swapping positions alone counts as updates.
	reordered, err := store.Sync(ctx, []Tool{
		{ID: "P-001", Category: "providers", Name: "Alpha", TopUp: boolPtr(true), Subscribe: boolPtr(false)},
		{ID: "P-002", Category: "providers", Name: "Delta", TopUp: boolPtr(false), Subscribe: boolPtr(false)},
		{ID: "ADE-001", Category: "ade", Name: "Gamma", AIFeatures: []string{"Chat"}},
	})
	if err != nil {
		t.Fatalf("reordered Sync() error = %v", err)
	}
	wantReordered := SyncResult{Total: 3, Updated: 2, Unchanged: 1}
	if reordered != wantReordered {
		t.Fatalf("reordered Sync() = %+v, want %+v", reordered, wantReordered)
	}

	cleared, err := store.Sync(ctx, nil)
	if err != nil {
		t.Fatalf("clear Sync() error = %v", err)
	}
	wantCleared := SyncResult{Deleted: 3}
	if cleared != wantCleared {
		t.Fatalf("clear Sync() = %+v, want %+v", cleared, wantCleared)
	}
}

func TestMemoryStoreClonesMutatedSlicesAndPointers(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	topUp := true
	features := []string{"Chat"}
	if _, err := store.Sync(ctx, []Tool{
		{ID: "ADE-001", Category: "ade", Name: "Cursor", TopUp: &topUp, AIFeatures: features},
	}); err != nil {
		t.Fatalf("Sync() error = %v", err)
	}
	topUp = false
	features[0] = "Mutated"

	got, err := store.Get(ctx, "ADE-001")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got.TopUp == nil || !*got.TopUp || !slices.Equal(got.AIFeatures, []string{"Chat"}) {
		t.Fatalf("stored tool mutated by caller: %+v", got)
	}
}

func TestMemoryStoreSyncPreservesIndonesianCreatorFlag(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	if _, err := store.Sync(ctx, []Tool{
		{ID: "P-001", Category: "providers", Name: "Alpha", IndonesianCreator: true},
		{ID: "P-002", Category: "providers", Name: "Beta"},
	}); err != nil {
		t.Fatalf("Sync() error = %v", err)
	}

	res, err := store.Sync(ctx, []Tool{
		{ID: "P-001", Category: "providers", Name: "Alpha"},
		{ID: "P-002", Category: "providers", Name: "Beta"},
	})
	if err != nil {
		t.Fatalf("re-Sync() error = %v", err)
	}
	if want := (SyncResult{Total: 2, Unchanged: 2}); res != want {
		t.Fatalf("re-Sync() = %+v, want %+v", res, want)
	}

	got, err := store.Get(ctx, "P-001")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if !got.IndonesianCreator {
		t.Fatalf("Get(P-001).IndonesianCreator = false, want preserved true")
	}

	only, err := store.List(ctx, ListFilter{IndonesianOnly: true})
	if err != nil {
		t.Fatalf("List(IndonesianOnly) error = %v", err)
	}
	if ids := idsCSV(only); ids != "P-001" {
		t.Fatalf("List(IndonesianOnly) ids = %s, want P-001", ids)
	}
}
