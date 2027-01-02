package tools

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fixtureServer serves the four trimmed real source files at /providers.md,
// /codingagents.md, /ade.md, and /personalagents.md, the same paths the raw
// GitHub base uses. The whole fetch path runs: request, body read, table parse,
// replace.
func fixtureServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	for _, cat := range categories {
		name := cat.file
		mux.HandleFunc("/"+name, func(w http.ResponseWriter, r *http.Request) {
			http.ServeFile(w, r, filepath.Join("testdata", name))
		})
	}
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func newTestService(t *testing.T, server *httptest.Server) (*Service, *MemoryStore) {
	t.Helper()
	store := NewMemoryStore()
	svc := NewServiceWithSource(store, nil, server.URL)
	svc.source.client = server.Client()
	return svc, store
}

// listTools reads the store, failing the test on any error.
func listTools(t *testing.T, store *MemoryStore) []Tool {
	t.Helper()
	list, err := store.List(context.Background(), ListFilter{})
	if err != nil {
		t.Fatalf("store.List() error = %v", err)
	}
	return list
}

// idsCSV renders row ids as one comma-joined string. Sorting assertions read
// better as a whole sequence than as a pile of index checks.
func idsCSV(rows []Tool) string {
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return strings.Join(ids, ",")
}

func TestNewServiceFillsSourceDefaults(t *testing.T) {
	svc := NewService(NewMemoryStore(), nil)
	if svc.source.rawBase != defaultRawBase {
		t.Fatalf("rawBase = %q, want %q", svc.source.rawBase, defaultRawBase)
	}
	if svc.source.localDir != "" {
		t.Fatalf("localDir = %q, want empty", svc.source.localDir)
	}
	if svc.source.pageBase != defaultPageBase {
		t.Fatalf("pageBase = %q, want %q", svc.source.pageBase, defaultPageBase)
	}
	if svc.source.client == nil || svc.source.client.Timeout != fetchTimeout {
		t.Fatal("client = nil or missing the fetch timeout")
	}
}

func TestSyncStoresAllCategoriesInOrder(t *testing.T) {
	svc, store := newTestService(t, fixtureServer(t))

	res, err := svc.Sync(context.Background())
	if err != nil {
		t.Fatalf("Sync() error = %v", err)
	}
	want := SyncResult{Total: 13, Inserted: 13}
	if res != want {
		t.Fatalf("Sync() = %+v, want %+v", res, want)
	}

	list := listTools(t, store)
	if len(list) != 13 {
		t.Fatalf("len(list) = %d, want 13", len(list))
	}
	if list[0].ID != "P-001" || list[4].ID != "CA-001" || list[9].ID != "ADE-048" || list[12].ID != "PA-056" {
		t.Fatalf("order = %q %q %q %q, want P-001 first, CA-001, ADE-048, then PA-056 last",
			list[0].ID, list[4].ID, list[9].ID, list[12].ID)
	}
	for _, tool := range list {
		if tool.Category == "" || tool.Name == "" || tool.Status == "" {
			t.Fatalf("tool %q misses mapped fields: %+v", tool.ID, tool)
		}
	}
}

func TestSyncTwiceIsIdempotent(t *testing.T) {
	svc, store := newTestService(t, fixtureServer(t))
	ctx := context.Background()

	first, err := svc.Sync(ctx)
	if err != nil {
		t.Fatalf("first Sync() error = %v", err)
	}
	if first != (SyncResult{Total: 13, Inserted: 13}) {
		t.Fatalf("first Sync() = %+v, want Total=13 Inserted=13", first)
	}
	second, err := svc.Sync(ctx)
	if err != nil {
		t.Fatalf("second Sync() error = %v", err)
	}
	if second != (SyncResult{Total: 13, Unchanged: 13}) {
		t.Fatalf("second Sync() = %+v, want Total=13 Unchanged=13", second)
	}
	if list := listTools(t, store); len(list) != 13 {
		t.Fatalf("len(list) = %d after the second sync, want 13", len(list))
	}
}

func TestNewServiceWithSourceTrimsTrailingSlashOnHTTP(t *testing.T) {
	server := fixtureServer(t)
	store := NewMemoryStore()
	svc := NewServiceWithSource(store, nil, server.URL+"/")
	svc.source.client = server.Client()

	res, err := svc.Sync(context.Background())
	if err != nil {
		t.Fatalf("Sync() error = %v", err)
	}
	if res != (SyncResult{Total: 13, Inserted: 13}) {
		t.Fatalf("Sync() = %+v, want Total=13 Inserted=13", res)
	}
}

func TestSyncFromLocalDirectoryAndReconciliation(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	for _, cat := range categories {
		raw, err := os.ReadFile(filepath.Join("testdata", cat.file))
		if err != nil {
			t.Fatalf("read fixture %s: %v", cat.file, err)
		}
		if err := os.WriteFile(filepath.Join(dir, cat.file), raw, 0o600); err != nil {
			t.Fatalf("write fixture %s: %v", cat.file, err)
		}
	}

	store := NewMemoryStore()
	svc := NewServiceWithSource(store, nil, dir)

	first, err := svc.Sync(ctx)
	if err != nil {
		t.Fatalf("first Sync() error = %v", err)
	}
	if first != (SyncResult{Total: 13, Inserted: 13}) {
		t.Fatalf("first Sync() = %+v, want Total=13 Inserted=13", first)
	}

	noop, err := svc.Sync(ctx)
	if err != nil {
		t.Fatalf("noop Sync() error = %v", err)
	}
	if noop != (SyncResult{Total: 13, Unchanged: 13}) {
		t.Fatalf("noop Sync() = %+v, want Total=13 Unchanged=13", noop)
	}

	// Mutate ade.md: keep ADE-001 unchanged, update ADE-012 name, delete ADE-048,
	// add ADE-099 at the end so all earlier categories keep their positions.
	updatedADE := `# ADE
| ID | Tool | AI Features | Website | Status | Updated |
|----|------|-------------|---------|--------|---------|
| ADE-001 | Cursor | Chat, Generate, Autocomplete, Agent | [cursor.com](https://cursor.com) | ✅ Active | 12 Jul 2026 |
| ADE-012 | Warp Pro | AI Terminal, Agent Mode, Warp Drive, IDE-like Editing | [warp.dev](https://www.warp.dev) | ✅ Active | 22 Jul 2026 |
| ADE-099 | Nova IDE | Agent Mode | [nova.dev](https://nova.dev) | ✅ Active | 01 Oct 2026 |
`
	if err := os.WriteFile(filepath.Join(dir, "ade.md"), []byte(updatedADE), 0o600); err != nil {
		t.Fatalf("write updated ade.md: %v", err)
	}

	diff, err := svc.Sync(ctx)
	if err != nil {
		t.Fatalf("diff Sync() error = %v", err)
	}
	wantDiff := SyncResult{Total: 13, Inserted: 1, Updated: 1, Deleted: 1, Unchanged: 11}
	if diff != wantDiff {
		t.Fatalf("diff Sync() = %+v, want %+v", diff, wantDiff)
	}

	warp, err := svc.Get(ctx, "ADE-012")
	if err != nil || warp.Name != "Warp Pro" {
		t.Fatalf("Get(ADE-012) = %+v, err=%v, want Warp Pro", warp, err)
	}
	if _, err := svc.Get(ctx, "ADE-048"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get(ADE-048) error = %v, want ErrNotFound", err)
	}
	if _, err := svc.Get(ctx, "ADE-099"); err != nil {
		t.Fatalf("Get(ADE-099) error = %v", err)
	}
}

func TestSyncLocalDirectoryValidationErrorsPreserveSnapshot(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	for _, cat := range categories {
		raw, err := os.ReadFile(filepath.Join("testdata", cat.file))
		if err != nil {
			t.Fatalf("read fixture %s: %v", cat.file, err)
		}
		if err := os.WriteFile(filepath.Join(dir, cat.file), raw, 0o600); err != nil {
			t.Fatalf("write fixture %s: %v", cat.file, err)
		}
	}

	store := NewMemoryStore()
	svc := NewServiceWithSource(store, nil, dir)
	if _, err := svc.Sync(ctx); err != nil {
		t.Fatalf("initial Sync() error = %v", err)
	}

	t.Run("invalid utf-8", func(t *testing.T) {
		orig, _ := os.ReadFile(filepath.Join(dir, "ade.md"))
		t.Cleanup(func() { _ = os.WriteFile(filepath.Join(dir, "ade.md"), orig, 0o600) })

		if err := os.WriteFile(filepath.Join(dir, "ade.md"), []byte{0xff, 0xfe, 0xfd}, 0o600); err != nil {
			t.Fatalf("write invalid utf-8: %v", err)
		}
		if _, err := svc.Sync(ctx); err == nil {
			t.Fatal("Sync() error = nil, want utf-8 failure")
		}
		if len(listTools(t, store)) != 13 {
			t.Fatalf("snapshot clobbered after utf-8 error")
		}
	})

	t.Run("exceeds size limit", func(t *testing.T) {
		orig, _ := os.ReadFile(filepath.Join(dir, "ade.md"))
		t.Cleanup(func() { _ = os.WriteFile(filepath.Join(dir, "ade.md"), orig, 0o600) })

		oversize := make([]byte, maxFileBytes+1)
		for i := range oversize {
			oversize[i] = 'a'
		}
		if err := os.WriteFile(filepath.Join(dir, "ade.md"), oversize, 0o600); err != nil {
			t.Fatalf("write oversize file: %v", err)
		}
		if _, err := svc.Sync(ctx); err == nil {
			t.Fatal("Sync() error = nil, want size limit failure")
		}
		if len(listTools(t, store)) != 13 {
			t.Fatalf("snapshot clobbered after size error")
		}
	})

	t.Run("missing file", func(t *testing.T) {
		orig, _ := os.ReadFile(filepath.Join(dir, "ade.md"))
		t.Cleanup(func() { _ = os.WriteFile(filepath.Join(dir, "ade.md"), orig, 0o600) })

		if err := os.Remove(filepath.Join(dir, "ade.md")); err != nil {
			t.Fatalf("remove ade.md: %v", err)
		}
		if _, err := svc.Sync(ctx); err == nil {
			t.Fatal("Sync() error = nil, want missing file failure")
		}
		if len(listTools(t, store)) != 13 {
			t.Fatalf("snapshot clobbered after missing file error")
		}
	})
}

func TestSyncFailureKeepsTheLastSnapshot(t *testing.T) {
	server := fixtureServer(t)
	svc, store := newTestService(t, server)
	ctx := context.Background()

	if _, err := svc.Sync(ctx); err != nil {
		t.Fatalf("first Sync() error = %v", err)
	}

	// The source starts failing: ade.md answers 500. The whole run aborts and
	// the snapshot from the good run keeps serving.
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "ade.md") {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		http.ServeFile(w, r, filepath.Join("testdata", filepath.Base(r.URL.Path)))
	}))
	t.Cleanup(broken.Close)
	svc.source.rawBase = broken.URL

	if _, err := svc.Sync(ctx); err == nil {
		t.Fatal("Sync() error = nil, want a failure")
	}
	if list := listTools(t, store); len(list) != 13 {
		t.Fatalf("len(list) = %d after a failed sync, want the 13 old rows", len(list))
	}
}

func TestListFiltersCategoryAndQuery(t *testing.T) {
	svc, _ := newTestService(t, fixtureServer(t))
	ctx := context.Background()
	if _, err := svc.Sync(ctx); err != nil {
		t.Fatalf("Sync() error = %v", err)
	}

	bySlug, err := svc.List(ctx, ListFilter{Category: "coding-agents"})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(bySlug.Data) != 3 || bySlug.Data[0].ID != "CA-001" || bySlug.Meta.Total != 3 {
		t.Fatalf("by slug = %+v, want the 3 coding agents", bySlug)
	}

	byPrefix, err := svc.List(ctx, ListFilter{Category: "ADE"})
	if err != nil {
		t.Fatalf("List() by prefix error = %v", err)
	}
	if len(byPrefix.Data) != 3 || byPrefix.Data[0].ID != "ADE-001" || byPrefix.Meta.Total != 3 {
		t.Fatalf("by prefix = %+v, want the 3 ADE rows", byPrefix)
	}

	personal, err := svc.List(ctx, ListFilter{Category: "personal-agents"})
	if err != nil {
		t.Fatalf("List() personal-agents error = %v", err)
	}
	if ids := idsCSV(personal.Data); ids != "PA-001,PA-003,PA-056" || personal.Meta.Total != 3 {
		t.Fatalf("personal-agents = %+v, want the 3 personal agents in catalog order", personal)
	}
	personalByPrefix, err := svc.List(ctx, ListFilter{Category: "pa"})
	if err != nil {
		t.Fatalf("List() personal prefix error = %v", err)
	}
	if ids := idsCSV(personalByPrefix.Data); ids != "PA-001,PA-003,PA-056" {
		t.Fatalf("personal prefix ids = %s, want the 3 personal agents", ids)
	}

	found, err := svc.List(ctx, ListFilter{Query: "cursor"})
	if err != nil {
		t.Fatalf("List() query error = %v", err)
	}
	if len(found.Data) != 1 || found.Data[0].ID != "ADE-001" || found.Meta.Total != 1 {
		t.Fatalf("query cursor = %+v, want only ADE-001 Cursor", found)
	}

	both, err := svc.List(ctx, ListFilter{Category: "providers", Query: "openai"})
	if err != nil {
		t.Fatalf("List() combined error = %v", err)
	}
	if len(both.Data) != 1 || both.Data[0].ID != "P-001" || both.Meta.Total != 1 {
		t.Fatalf("combined filter = %+v, want only P-001", both)
	}
}

// TestListQueryUsesTheFullSearchHaystack pins the field set the server-side
// search covers. The browser filter this endpoint replaced matched name,
// website label, status, minimum spend, and the ADE feature list, so a
// name-only regression would silently shrink every search result.
func TestListQueryUsesTheFullSearchHaystack(t *testing.T) {
	svc, _ := newTestService(t, fixtureServer(t))
	ctx := context.Background()
	if _, err := svc.Sync(ctx); err != nil {
		t.Fatalf("Sync() error = %v", err)
	}

	for _, tc := range []struct {
		query string
		want  string
		total int
	}{
		{"cursor", "ADE-001", 1},
		{"groq.com", "P-005", 1},
		{"pay-as-you-go", "P-005", 1},
		{"autocomplete", "ADE-001", 1},
		{"active", "P-001,P-005,P-026,P-153,CA-001,CA-018,CA-054,ADE-001,ADE-012,ADE-048,PA-001,PA-003,PA-056", 13},
		{"  CURSOR  ", "ADE-001", 1},
	} {
		got, err := svc.List(ctx, ListFilter{Query: tc.query})
		if err != nil {
			t.Fatalf("List(%q) error = %v", tc.query, err)
		}
		if joined := idsCSV(got.Data); joined != tc.want {
			t.Fatalf("List(%q) ids = %s, want %s", tc.query, joined, tc.want)
		}
		if got.Meta.Total != tc.total {
			t.Fatalf("List(%q) total = %d, want %d", tc.query, got.Meta.Total, tc.total)
		}
	}

	none, err := svc.List(ctx, ListFilter{Query: "zzz-not-a-tool"})
	if err != nil {
		t.Fatalf("List(no match) error = %v", err)
	}
	if len(none.Data) != 0 || none.Meta.Total != 0 || none.Meta.TotalPages != 0 {
		t.Fatalf("List(no match) = %+v, want an empty page with zero totals", none)
	}
}

// TestListQueryCombinesWithGroupAndPage pins q next to the other filters: the
// total counts only the rows the combined filter matches, and the last page
// carries the remainder.
func TestListQueryCombinesWithGroupAndPage(t *testing.T) {
	svc, _ := newTestService(t, fixtureServer(t))
	ctx := context.Background()
	if _, err := svc.Sync(ctx); err != nil {
		t.Fatalf("Sync() error = %v", err)
	}

	// "agent" reaches the ADE feature list on all three ADE rows (and the
	// OpenAgentic.id name, which the group filter drops).
	got, err := svc.List(ctx, ListFilter{Category: "ade", Query: "agent", Sort: SortName, Page: 2, PerPage: 2})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if ids := idsCSV(got.Data); ids != "ADE-048" {
		t.Fatalf("page 2 ids = %s, want the last ADE row by name", ids)
	}
	if got.Meta != (PageMeta{Page: 2, PerPage: 2, Total: 3, TotalPages: 2}) {
		t.Fatalf("meta = %+v, want 2/2/3/2", got.Meta)
	}
}

func TestListRejectsBadFilters(t *testing.T) {
	svc, _ := newTestService(t, fixtureServer(t))
	ctx := context.Background()

	if _, err := svc.List(ctx, ListFilter{Category: "nope"}); !errors.Is(err, ErrUnknownCategory) {
		t.Fatalf("List() unknown category error = %v, want ErrUnknownCategory", err)
	}
	if _, err := svc.List(ctx, ListFilter{Query: "a\x00b"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("List() NUL query error = %v, want ErrInvalidInput", err)
	}
	if _, err := svc.List(ctx, ListFilter{Category: "p\x00roviders"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("List() NUL category error = %v, want ErrInvalidInput", err)
	}
}

// TestListSortsByNameAndUpdated pins the two sort keys. Name order is
// case-insensitive and every tie breaks by id ascending in both directions, so
// a page boundary can never repeat or drop a row.
func TestListSortsByNameAndUpdated(t *testing.T) {
	svc, _ := newTestService(t, fixtureServer(t))
	ctx := context.Background()
	if _, err := svc.Sync(ctx); err != nil {
		t.Fatalf("Sync() error = %v", err)
	}

	// The fixtures hold Cursor, Devin, GitHub Copilot, Groq, HematToken, Meta
	// Muse, OmO, OpenAgentic.id, OpenAI, Perplexity Computer, Poke, Warp and
	// Zuse. "OmO" lands before "OpenAI" because "om" precedes "op".
	nameAsc := "ADE-001,CA-018,CA-001,P-005,P-153,PA-001,CA-054,P-026,P-001,PA-056,PA-003,ADE-012,ADE-048"
	nameDesc := "ADE-048,ADE-012,PA-003,PA-056,P-001,P-026,CA-054,PA-001,P-153,P-005,CA-001,CA-018,ADE-001"
	// Four rows share 2026-07-12 and two share 2026-09-24. The id tie-break keeps
	// each run in id order even when the date order is reversed. The three PA
	// rows share 2027-01-01, the newest date in the catalog.
	updatedAsc := "ADE-001,CA-001,P-001,P-005,ADE-012,CA-018,P-026,P-153,ADE-048,CA-054,PA-001,PA-003,PA-056"
	updatedDesc := "PA-001,PA-003,PA-056,ADE-048,CA-054,P-153,P-026,ADE-012,CA-018,ADE-001,CA-001,P-001,P-005"

	for _, tc := range []struct {
		name   string
		filter ListFilter
		want   string
	}{
		{"name asc", ListFilter{Sort: SortName, Order: OrderAsc}, nameAsc},
		{"name desc", ListFilter{Sort: SortName, Order: OrderDesc}, nameDesc},
		{"name without order", ListFilter{Sort: SortName}, nameAsc},
		{"updated asc", ListFilter{Sort: SortUpdated, Order: OrderAsc}, updatedAsc},
		{"updated desc", ListFilter{Sort: SortUpdated, Order: OrderDesc}, updatedDesc},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := svc.List(ctx, tc.filter)
			if err != nil {
				t.Fatalf("List(%+v) error = %v", tc.filter, err)
			}
			if joined := idsCSV(got.Data); joined != tc.want {
				t.Fatalf("List(%+v) ids = %s, want %s", tc.filter, joined, tc.want)
			}
		})
	}
}

// TestListGroupVocabulary pins every spelling of the group filter. Each one
// selects a single category; "all" and an empty filter select the catalog.
func TestListGroupVocabulary(t *testing.T) {
	svc, _ := newTestService(t, fixtureServer(t))
	ctx := context.Background()
	if _, err := svc.Sync(ctx); err != nil {
		t.Fatalf("Sync() error = %v", err)
	}

	whole := "P-001,P-005,P-026,P-153,CA-001,CA-018,CA-054,ADE-001,ADE-012,ADE-048,PA-001,PA-003,PA-056"
	for _, tc := range []struct {
		group string
		want  string
		total int
	}{
		{"", whole, 13},
		{"all", whole, 13},
		{"ALL", whole, 13},
		{"provider", "P-001,P-005,P-026,P-153", 4},
		{"providers", "P-001,P-005,P-026,P-153", 4},
		{"p", "P-001,P-005,P-026,P-153", 4},
		{"coding-agent", "CA-001,CA-018,CA-054", 3},
		{"coding_agent", "CA-001,CA-018,CA-054", 3},
		{"coding agent", "CA-001,CA-018,CA-054", 3},
		{"coding-agents", "CA-001,CA-018,CA-054", 3},
		{"ca", "CA-001,CA-018,CA-054", 3},
		{"ade", "ADE-001,ADE-012,ADE-048", 3},
		{"ADE", "ADE-001,ADE-012,ADE-048", 3},
		{"personal-agent", "PA-001,PA-003,PA-056", 3},
		{"personal_agent", "PA-001,PA-003,PA-056", 3},
		{"personal agent", "PA-001,PA-003,PA-056", 3},
		{"personal-agents", "PA-001,PA-003,PA-056", 3},
		{"pa", "PA-001,PA-003,PA-056", 3},
		{"PA", "PA-001,PA-003,PA-056", 3},
	} {
		got, err := svc.List(ctx, ListFilter{Category: tc.group})
		if err != nil {
			t.Fatalf("List(group=%q) error = %v", tc.group, err)
		}
		if joined := idsCSV(got.Data); joined != tc.want {
			t.Fatalf("List(group=%q) ids = %s, want %s", tc.group, joined, tc.want)
		}
		if got.Meta.Total != tc.total {
			t.Fatalf("List(group=%q) total = %d, want %d", tc.group, got.Meta.Total, tc.total)
		}
	}
}

// TestListPagesTheCatalog pins the window the page parameters cut, plus the
// metadata that travels with it. A page past the end is empty but still reports
// the real total, so the client can tell "no more" from "nothing matched".
func TestListPagesTheCatalog(t *testing.T) {
	svc, _ := newTestService(t, fixtureServer(t))
	ctx := context.Background()
	if _, err := svc.Sync(ctx); err != nil {
		t.Fatalf("Sync() error = %v", err)
	}
	page := func(n int) ListFilter {
		return ListFilter{Sort: SortName, Page: n, PerPage: 4}
	}

	first, err := svc.List(ctx, page(1))
	if err != nil {
		t.Fatalf("List(page=1) error = %v", err)
	}
	if ids := idsCSV(first.Data); ids != "ADE-001,CA-018,CA-001,P-005" {
		t.Fatalf("page 1 ids = %s, want the first 4 by name", ids)
	}
	if first.Meta != (PageMeta{Page: 1, PerPage: 4, Total: 13, TotalPages: 4}) {
		t.Fatalf("page 1 meta = %+v, want 1/4/13/4", first.Meta)
	}

	middle, err := svc.List(ctx, page(2))
	if err != nil {
		t.Fatalf("List(page=2) error = %v", err)
	}
	if ids := idsCSV(middle.Data); ids != "P-153,PA-001,CA-054,P-026" {
		t.Fatalf("page 2 ids = %s, want the middle 4 by name", ids)
	}

	third, err := svc.List(ctx, page(3))
	if err != nil {
		t.Fatalf("List(page=3) error = %v", err)
	}
	if ids := idsCSV(third.Data); ids != "P-001,PA-056,PA-003,ADE-012" {
		t.Fatalf("page 3 ids = %s, want rows 9 to 12 by name", ids)
	}

	last, err := svc.List(ctx, page(4))
	if err != nil {
		t.Fatalf("List(page=4) error = %v", err)
	}
	if ids := idsCSV(last.Data); ids != "ADE-048" {
		t.Fatalf("page 4 ids = %s, want the last row by name", ids)
	}

	past, err := svc.List(ctx, page(9))
	if err != nil {
		t.Fatalf("List(page=9) error = %v", err)
	}
	if len(past.Data) != 0 {
		t.Fatalf("page 9 ids = %s, want no rows", idsCSV(past.Data))
	}
	if past.Meta != (PageMeta{Page: 9, PerPage: 4, Total: 13, TotalPages: 4}) {
		t.Fatalf("page 9 meta = %+v, want 9/4/13/4", past.Meta)
	}
}

// TestListRejectsBadSortAndPaging pins the values the catalog refuses, and
// confirms a lone order is dropped rather than rejected.
func TestListRejectsBadSortAndPaging(t *testing.T) {
	svc, _ := newTestService(t, fixtureServer(t))
	ctx := context.Background()
	if _, err := svc.Sync(ctx); err != nil {
		t.Fatalf("Sync() error = %v", err)
	}

	for _, filter := range []ListFilter{
		{Sort: "price"},
		{Sort: SortName, Order: "sideways"},
		{Sort: SortUpdated, Order: "up"},
		{Page: -1},
		{Page: 1, PerPage: -5},
		{Page: 1, PerPage: MaxPerPage + 1},
	} {
		if _, err := svc.List(ctx, filter); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("List(%+v) error = %v, want ErrInvalidInput", filter, err)
		}
	}

	kept, err := svc.List(ctx, ListFilter{Order: OrderDesc, PerPage: 1})
	if err != nil {
		t.Fatalf("List() order only error = %v", err)
	}
	if kept.Meta != (PageMeta{Page: 1, PerPage: 1, Total: 13, TotalPages: 13}) {
		t.Fatalf("List() order only meta = %+v, want the requested page size", kept.Meta)
	}
}

func TestGetFindsToolCaseInsensitive(t *testing.T) {
	svc, _ := newTestService(t, fixtureServer(t))
	ctx := context.Background()
	if _, err := svc.Sync(ctx); err != nil {
		t.Fatalf("Sync() error = %v", err)
	}

	tool, err := svc.Get(ctx, "ca-018")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if tool.ID != "CA-018" || tool.Name != "Devin" {
		t.Fatalf("Get() = %+v, want CA-018 Devin", tool)
	}

	if _, err := svc.Get(ctx, "XX-999"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get() unknown id error = %v, want ErrNotFound", err)
	}
	if _, err := svc.Get(ctx, " \x00 "); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get() NUL id error = %v, want ErrNotFound", err)
	}
}

func TestCategoriesReportsTheMapping(t *testing.T) {
	svc, _ := newTestService(t, fixtureServer(t))
	ctx := context.Background()
	if _, err := svc.Sync(ctx); err != nil {
		t.Fatalf("Sync() error = %v", err)
	}

	list, err := svc.Categories(ctx)
	if err != nil {
		t.Fatalf("Categories() error = %v", err)
	}
	if len(list) != 4 {
		t.Fatalf("len(categories) = %d, want 4", len(list))
	}
	want := []struct {
		slug, name, prefix, file string
		count                    int
	}{
		{"providers", "Providers", "P", "providers.md", 4},
		{"coding-agents", "Coding Agents", "CA", "codingagents.md", 3},
		{"ade", "AI Dev Environment", "ADE", "ade.md", 3},
		{"personal-agents", "Personal AI Agents", "PA", "personalagents.md", 3},
	}
	for i, w := range want {
		got := list[i]
		if got.Slug != w.slug || got.Name != w.name || got.Prefix != w.prefix || got.SourceFile != w.file || got.Count != w.count {
			t.Fatalf("categories[%d] = %+v, want slug=%q name=%q prefix=%q file=%q count=%d",
				i, got, w.slug, w.name, w.prefix, w.file, w.count)
		}
		if got.SourceURL != defaultPageBase+"/"+w.file {
			t.Fatalf("categories[%d].SourceURL = %q, want the GitHub page for %q", i, got.SourceURL, w.file)
		}
	}
}
