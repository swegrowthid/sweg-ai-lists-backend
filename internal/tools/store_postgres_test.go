package tools

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/swegrowthid/sweg-ai-lists-backend/internal/platform/db"
)

func TestNewPostgresStorePanicsOnNilDB(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("NewPostgresStore(nil) did not panic")
		}
	}()
	NewPostgresStore(nil)
}

func TestBuildSyncPayloadDeduplicatesAndNormalizes(t *testing.T) {
	payload, ids, err := buildSyncPayload([]Tool{
		{
			ID:           "P-001",
			Category:     "providers",
			Name:         "OpenAI",
			Website:      "https://openai.com",
			WebsiteLabel: "openai.com",
			Status:       "active",
			Updated:      "2026-07-12",
			TopUp:        boolPtr(true),
			Subscribe:    boolPtr(false),
			MinSpend:     "$5",
			Votes:        99,
			Voted:        true,
		},
		{
			ID:       "P-001",
			Category: "providers",
			Name:     "Duplicate Ignored",
		},
		{
			ID:         "CA-001",
			Category:   "coding-agents",
			Name:       "Copilot",
			Status:     "active",
			AIFeatures: []string{},
		},
		{
			ID:         "ADE-001",
			Category:   "ade",
			Name:       "Cursor",
			Status:     "active",
			AIFeatures: []string{"Chat", "Agent"},
		},
	})
	if err != nil {
		t.Fatalf("buildSyncPayload() error = %v", err)
	}
	if !slices.Equal(ids, []string{"P-001", "CA-001", "ADE-001"}) {
		t.Fatalf("ids = %v, want [P-001 CA-001 ADE-001]", ids)
	}

	var raw []map[string]any
	if err := json.Unmarshal(payload, &raw); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if len(raw) != 3 {
		t.Fatalf("len(payload) = %d, want 3", len(raw))
	}
	if raw[0]["position"] != float64(0) || raw[0]["name"] != "OpenAI" || raw[0]["top_up"] != true || raw[0]["subscribe"] != false {
		t.Fatalf("row 0 = %+v", raw[0])
	}
	if raw[0]["ai_features"] != nil {
		t.Fatalf("row 0 ai_features = %#v, want nil", raw[0]["ai_features"])
	}
	if raw[1]["position"] != float64(1) || raw[1]["top_up"] != nil || raw[1]["subscribe"] != nil || raw[1]["ai_features"] != nil {
		t.Fatalf("row 1 nullable fields = %+v, want nil", raw[1])
	}
	if raw[2]["position"] != float64(2) {
		t.Fatalf("row 2 position = %v, want 2", raw[2]["position"])
	}
	features, ok := raw[2]["ai_features"].([]any)
	if !ok || len(features) != 2 || features[0] != "Chat" || features[1] != "Agent" {
		t.Fatalf("row 2 ai_features = %#v, want [Chat Agent]", raw[2]["ai_features"])
	}
}

func TestToolsWhereBuildsExpectedClauses(t *testing.T) {
	where, args := toolsWhere(ListFilter{})
	if where != "TRUE" || len(args) != 0 {
		t.Fatalf("empty filter = (%q, %v), want (TRUE, [])", where, args)
	}

	where, args = toolsWhere(ListFilter{Query: "   "})
	if where != "TRUE" || len(args) != 0 {
		t.Fatalf("blank query = (%q, %v), want (TRUE, [])", where, args)
	}

	where, args = toolsWhere(ListFilter{IndonesianOnly: true})
	if where != "is_indonesian_creator = TRUE" || len(args) != 0 {
		t.Fatalf("indonesian filter = (%q, %v), want (is_indonesian_creator = TRUE, [])", where, args)
	}

	where, args = toolsWhere(ListFilter{Category: "providers", Query: ` 100%_a\b `})
	if !strings.Contains(where, "category = $1") || !strings.Contains(where, `ILIKE $2 ESCAPE '\'`) {
		t.Fatalf("where = %q", where)
	}
	if len(args) != 2 || args[0] != "providers" || args[1] != `%100\%\_a\\b%` {
		t.Fatalf("args = %#v, want [providers %%100\\%%\\_a\\\\b%%]", args)
	}
}

func TestToolsOrderByMatchesContract(t *testing.T) {
	cases := []struct {
		sort, order string
		want        string
	}{
		{"", "", `position ASC, id COLLATE "C" ASC`},
		{"", OrderDesc, `position ASC, id COLLATE "C" ASC`},
		{SortName, OrderAsc, `LOWER(name) COLLATE "C" ASC, id COLLATE "C" ASC`},
		{SortName, OrderDesc, `LOWER(name) COLLATE "C" DESC, id COLLATE "C" ASC`},
		{SortUpdated, OrderAsc, `updated COLLATE "C" ASC, id COLLATE "C" ASC`},
		{SortUpdated, OrderDesc, `updated COLLATE "C" DESC, id COLLATE "C" ASC`},
		{"unknown", OrderDesc, `position ASC, id COLLATE "C" ASC`},
	}
	for _, tc := range cases {
		if got := toolsOrderBy(tc.sort, tc.order); got != tc.want {
			t.Fatalf("toolsOrderBy(%q, %q) = %q, want %q", tc.sort, tc.order, got, tc.want)
		}
	}
}

type fakeRow struct {
	vals []any
}

func (f fakeRow) Scan(dest ...any) error {
	for i := range dest {
		switch d := dest[i].(type) {
		case *string:
			*d = f.vals[i].(string)
		case *sql.NullBool:
			*d = f.vals[i].(sql.NullBool)
		case *sql.NullString:
			*d = f.vals[i].(sql.NullString)
		case *bool:
			*d = f.vals[i].(bool)
		}
	}
	return nil
}

func TestScanToolHandlesNullablesAndArrays(t *testing.T) {
	provider, err := scanTool(fakeRow{vals: []any{
		"P-001", "providers", "OpenAI", "https://openai.com", "openai.com",
		"active", "2026-07-12",
		sql.NullBool{Bool: true, Valid: true},
		sql.NullBool{Bool: false, Valid: true},
		"$5",
		sql.NullString{Valid: false},
		true,
	}})
	if err != nil {
		t.Fatalf("scanTool(provider) error = %v", err)
	}
	if !provider.IndonesianCreator {
		t.Fatalf("provider.IndonesianCreator = false, want true: %+v", provider)
	}
	if provider.TopUp == nil || !*provider.TopUp || provider.Subscribe == nil || *provider.Subscribe || provider.AIFeatures != nil {
		t.Fatalf("provider = %+v", provider)
	}

	ade, err := scanTool(fakeRow{vals: []any{
		"ADE-001", "ade", "Cursor", "https://cursor.com", "cursor.com",
		"active", "2026-07-12",
		sql.NullBool{Valid: false},
		sql.NullBool{Valid: false},
		"",
		sql.NullString{String: `["Chat","Agent"]`, Valid: true},
		false,
	}})
	if err != nil {
		t.Fatalf("scanTool(ade) error = %v", err)
	}
	if ade.TopUp != nil || ade.Subscribe != nil || !slices.Equal(ade.AIFeatures, []string{"Chat", "Agent"}) {
		t.Fatalf("ade = %+v", ade)
	}

	emptyFeatures, err := scanTool(fakeRow{vals: []any{
		"ADE-002", "ade", "Empty", "", "", "active", "",
		sql.NullBool{}, sql.NullBool{}, "",
		sql.NullString{String: `[]`, Valid: true},
		false,
	}})
	if err != nil {
		t.Fatalf("scanTool(empty features) error = %v", err)
	}
	if emptyFeatures.AIFeatures != nil {
		t.Fatalf("emptyFeatures.AIFeatures = %#v, want nil", emptyFeatures.AIFeatures)
	}

	_, err = scanTool(fakeRow{vals: []any{
		"ADE-003", "ade", "Bad", "", "", "active", "",
		sql.NullBool{}, sql.NullBool{}, "",
		sql.NullString{String: `not-json`, Valid: true},
		false,
	}})
	if err == nil {
		t.Fatal("scanTool(invalid json) error = nil, want error")
	}
}

func TestPostgresStoreIntegration(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DB_URL"))
	if dsn == "" {
		t.Skip("TEST_DB_URL is not set")
	}

	ctx := context.Background()
	pool, err := db.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("db.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = pool.Close() })

	var existing int
	if err := pool.DB.QueryRowContext(ctx, `SELECT count(*) FROM tools`).Scan(&existing); err != nil {
		t.Fatalf("check tools table: %v", err)
	}
	if existing > 0 {
		t.Skipf("tools table already holds %d rows; skipping to avoid clobbering existing data", existing)
	}
	t.Cleanup(func() {
		if _, err := pool.DB.ExecContext(context.Background(), `DELETE FROM tools`); err != nil {
			t.Errorf("cleanup tools table: %v", err)
			return
		}
		var remaining int
		if err := pool.DB.QueryRowContext(context.Background(), `SELECT count(*) FROM tools`).Scan(&remaining); err != nil {
			t.Errorf("verify cleanup count: %v", err)
		} else if remaining != 0 {
			t.Errorf("cleanup left %d rows in tools table", remaining)
		}
	})

	pgStore := NewPostgresStore(pool.DB)
	memStore := NewMemoryStore()

	pgSvc := NewServiceWithSource(pgStore, nil, "testdata")
	memSvc := NewServiceWithSource(memStore, nil, "testdata")

	firstPG, err := pgSvc.Sync(ctx)
	if err != nil {
		t.Fatalf("initial pg Sync() error = %v", err)
	}
	firstMem, err := memSvc.Sync(ctx)
	if err != nil {
		t.Fatalf("initial mem Sync() error = %v", err)
	}
	if firstPG != (SyncResult{Total: 13, Inserted: 13}) || firstPG != firstMem {
		t.Fatalf("initial Sync() pg=%+v mem=%+v, want Total=13 Inserted=13", firstPG, firstMem)
	}

	readUpdatedAt := func() map[string]time.Time {
		t.Helper()
		rows, err := pool.DB.QueryContext(ctx, `SELECT id, updated_at FROM tools`)
		if err != nil {
			t.Fatalf("query updated_at: %v", err)
		}
		defer func() { _ = rows.Close() }()
		out := map[string]time.Time{}
		for rows.Next() {
			var id string
			var ts time.Time
			if err := rows.Scan(&id, &ts); err != nil {
				t.Fatalf("scan updated_at: %v", err)
			}
			out[id] = ts.UTC()
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("rows updated_at: %v", err)
		}
		return out
	}

	beforeNoop := readUpdatedAt()
	time.Sleep(25 * time.Millisecond)

	noopPG, err := pgSvc.Sync(ctx)
	if err != nil {
		t.Fatalf("noop pg Sync() error = %v", err)
	}
	if noopPG != (SyncResult{Total: 13, Unchanged: 13}) {
		t.Fatalf("noop pg Sync() = %+v, want Total=13 Unchanged=13", noopPG)
	}
	afterNoop := readUpdatedAt()
	for id, prevTS := range beforeNoop {
		if !afterNoop[id].Equal(prevTS) {
			t.Fatalf("row %s updated_at changed on no-op sync: %v -> %v", id, prevTS, afterNoop[id])
		}
	}

	// Indonesian creator flag is curated in the DB: Postgres sync must preserve it.
	if _, err := pool.DB.ExecContext(ctx, `UPDATE tools SET is_indonesian_creator = true WHERE id = 'P-001'`); err != nil {
		t.Fatalf("flag P-001 indonesian: %v", err)
	}
	flaggedPG, err := pgSvc.Sync(ctx)
	if err != nil {
		t.Fatalf("pg Sync() after flag error = %v", err)
	}
	if flaggedPG != (SyncResult{Total: 13, Unchanged: 13}) {
		t.Fatalf("pg Sync() after flag = %+v, want Total=13 Unchanged=13", flaggedPG)
	}
	// Mirror the flag in the memory store so parity checks below stay valid.
	memCurrent, err := memStore.List(ctx, ListFilter{})
	if err != nil {
		t.Fatalf("memStore.List() error = %v", err)
	}
	for i := range memCurrent {
		if memCurrent[i].ID == "P-001" {
			memCurrent[i].IndonesianCreator = true
		}
	}
	if _, err := memStore.Sync(ctx, memCurrent); err != nil {
		t.Fatalf("memStore.Sync(flagged) error = %v", err)
	}
	flaggedTool, err := pgStore.Get(ctx, "P-001")
	if err != nil {
		t.Fatalf("pgStore.Get(P-001) error = %v", err)
	}
	if !flaggedTool.IndonesianCreator {
		t.Fatalf("pgStore.Get(P-001).IndonesianCreator = false, want preserved true")
	}
	onlyPG, err := pgStore.List(ctx, ListFilter{IndonesianOnly: true})
	if err != nil {
		t.Fatalf("pgStore.List(IndonesianOnly) error = %v", err)
	}
	if ids := idsCSV(onlyPG); ids != "P-001" {
		t.Fatalf("pgStore.List(IndonesianOnly) ids = %s, want P-001", ids)
	}
	onlyMem, err := memStore.List(ctx, ListFilter{IndonesianOnly: true})
	if err != nil {
		t.Fatalf("memStore.List(IndonesianOnly) error = %v", err)
	}
	if ids := idsCSV(onlyMem); ids != "P-001" {
		t.Fatalf("memStore.List(IndonesianOnly) ids = %s, want P-001", ids)
	}

	// Verify exact List parity against MemoryStore across sorts, filters, search, and nullables.
	filters := []ListFilter{
		{},
		{Category: "providers"},
		{Category: "coding-agents"},
		{Category: "ade"},
		{Category: "personal-agents"},
		{Sort: SortName, Order: OrderAsc},
		{Sort: SortName, Order: OrderDesc},
		{Sort: SortUpdated, Order: OrderAsc},
		{Sort: SortUpdated, Order: OrderDesc},
		{Query: "cursor"},
		{Query: "groq.com"},
		{Query: "pay-as-you-go"},
		{Query: "agent mode"},
		{Query: "  ALPHA  "},
		{Query: `100%_literal\`},
		{Category: "ade", Query: "agent", Sort: SortName, Order: OrderDesc},
		{IndonesianOnly: true},
	}
	for _, f := range filters {
		gotPG, err := pgStore.List(ctx, f)
		if err != nil {
			t.Fatalf("pgStore.List(%+v) error = %v", f, err)
		}
		if gotPG == nil {
			t.Fatalf("pgStore.List(%+v) returned nil slice, want []Tool{}", f)
		}
		gotMem, err := memStore.List(ctx, f)
		if err != nil {
			t.Fatalf("memStore.List(%+v) error = %v", f, err)
		}
		if !reflect.DeepEqual(gotPG, gotMem) {
			t.Fatalf("List(%+v) mismatch:\npg:  %+v\nmem: %+v", f, gotPG, gotMem)
		}
	}

	// Verify Get normalization and ErrNotFound.
	gotTool, err := pgStore.Get(ctx, " ca-018 ")
	if err != nil || gotTool.ID != "CA-018" || gotTool.TopUp != nil || gotTool.AIFeatures != nil {
		t.Fatalf("pgStore.Get(ca-018) = %+v, err=%v", gotTool, err)
	}
	if _, err := pgStore.Get(ctx, "XX-999"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("pgStore.Get(XX-999) error = %v, want ErrNotFound", err)
	}

	// Reconcile add + update + delete + unchanged in one transaction.
	current, err := memStore.List(ctx, ListFilter{})
	if err != nil {
		t.Fatalf("memStore.List() error = %v", err)
	}
	mutated := make([]Tool, 0, len(current))
	for _, row := range current {
		switch row.ID {
		case "ADE-048":
			continue
		case "ADE-012":
			row.Name = "Warp Updated"
		}
		mutated = append(mutated, row)
	}
	mutated = append(mutated, Tool{
		ID:           "ADE-099",
		Category:     "ade",
		Name:         "Nova %_\\ IDE",
		Website:      "https://nova.dev",
		WebsiteLabel: "nova.dev",
		Status:       "active",
		Updated:      "2026-10-01",
		AIFeatures:   []string{"Multi-agent"},
	})

	time.Sleep(25 * time.Millisecond)
	// Snapshot after the manual flag UPDATE: that statement fires the
	// updated_at trigger, so the pre-flag snapshot would always differ.
	beforeDiff := readUpdatedAt()
	diffPG, err := pgStore.Sync(ctx, mutated)
	if err != nil {
		t.Fatalf("diff pg Sync() error = %v", err)
	}
	diffMem, err := memStore.Sync(ctx, mutated)
	if err != nil {
		t.Fatalf("diff mem Sync() error = %v", err)
	}
	// Deleting ADE-048 shifts the three PA rows one position up, so they count as
	// updated next to the renamed ADE-012.
	wantDiff := SyncResult{Total: 13, Inserted: 1, Updated: 4, Deleted: 1, Unchanged: 8}
	if diffPG != wantDiff || diffPG != diffMem {
		t.Fatalf("diff Sync() pg=%+v mem=%+v, want %+v", diffPG, diffMem, wantDiff)
	}

	afterDiff := readUpdatedAt()
	if !afterDiff["ADE-012"].After(beforeDiff["ADE-012"]) {
		t.Fatalf("updated row ADE-012 updated_at did not advance: %v -> %v", beforeDiff["ADE-012"], afterDiff["ADE-012"])
	}
	if !afterDiff["P-001"].Equal(beforeDiff["P-001"]) {
		t.Fatalf("unchanged row P-001 updated_at changed: %v -> %v", beforeDiff["P-001"], afterDiff["P-001"])
	}

	// Verify LIKE metacharacter escaping matches literal "%_\" only.
	literalMatches, err := pgStore.List(ctx, ListFilter{Query: `%_\`})
	if err != nil {
		t.Fatalf("pgStore.List(literal like) error = %v", err)
	}
	if ids := idsCSV(literalMatches); ids != "ADE-099" {
		t.Fatalf("literal like ids = %q, want ADE-099", ids)
	}

	cleared, err := pgStore.Sync(ctx, nil)
	if err != nil {
		t.Fatalf("clear pg Sync() error = %v", err)
	}
	if cleared != (SyncResult{Deleted: 13}) {
		t.Fatalf("clear pg Sync() = %+v, want Deleted=13", cleared)
	}
}
