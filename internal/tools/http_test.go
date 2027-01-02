package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// newTestMux mounts the tools handler on a fresh mux, the same way app.New does.
func newTestMux(svc *Service) *http.ServeMux {
	mux := http.NewServeMux()
	NewHandler(svc, nil).RegisterRoutes(mux)
	return mux
}

func TestToolsEndpointListsTheCatalog(t *testing.T) {
	svc, _ := newTestService(t, fixtureServer(t))
	if _, err := svc.Sync(context.Background()); err != nil {
		t.Fatalf("Sync() error = %v", err)
	}
	mux := newTestMux(svc)

	res := httptest.NewRecorder()
	mux.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/tools", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body = %s", res.Code, http.StatusOK, res.Body.String())
	}
	var list ListResult
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(list.Data) != 13 || list.Meta.Total != 13 {
		t.Fatalf("list = %+v, want the whole catalog of 13", list)
	}
}

func TestToolsEndpointFiltersByCategoryAndQuery(t *testing.T) {
	svc, _ := newTestService(t, fixtureServer(t))
	if _, err := svc.Sync(context.Background()); err != nil {
		t.Fatalf("Sync() error = %v", err)
	}
	mux := newTestMux(svc)

	res := httptest.NewRecorder()
	mux.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/tools?category=coding-agents", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("category status = %d; body = %s", res.Code, res.Body.String())
	}
	var agents ListResult
	if err := json.Unmarshal(res.Body.Bytes(), &agents); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(agents.Data) != 3 || agents.Meta.Total != 3 {
		t.Fatalf("agents = %+v, want the 3 coding agents", agents)
	}

	res = httptest.NewRecorder()
	mux.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/tools?category=personal-agents", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("personal-agents status = %d; body = %s", res.Code, res.Body.String())
	}
	var personal ListResult
	if err := json.Unmarshal(res.Body.Bytes(), &personal); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if ids := idsCSV(personal.Data); ids != "PA-001,PA-003,PA-056" || personal.Meta.Total != 3 {
		t.Fatalf("personal-agents = %+v, want the 3 personal agents", personal)
	}

	res = httptest.NewRecorder()
	mux.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/tools?group=personal-agent", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("personal-agent group status = %d; body = %s", res.Code, res.Body.String())
	}
	var personalGroup ListResult
	if err := json.Unmarshal(res.Body.Bytes(), &personalGroup); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if ids := idsCSV(personalGroup.Data); ids != "PA-001,PA-003,PA-056" || personalGroup.Meta.Total != 3 {
		t.Fatalf("personal-agent group = %+v, want the 3 personal agents", personalGroup)
	}

	res = httptest.NewRecorder()
	mux.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/tools?q=warp", nil))
	var found ListResult
	if err := json.Unmarshal(res.Body.Bytes(), &found); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(found.Data) != 1 || found.Data[0].ID != "ADE-012" {
		t.Fatalf("q=warp = %+v, want only ADE-012", found)
	}

	res = httptest.NewRecorder()
	mux.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/tools?category=nope", nil))
	if res.Code != http.StatusBadRequest {
		t.Fatalf("unknown category status = %d, want %d", res.Code, http.StatusBadRequest)
	}
	if body := strings.TrimSpace(res.Body.String()); body != "unknown category" {
		t.Fatalf("unknown category body = %q", body)
	}

	res = httptest.NewRecorder()
	mux.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/tools?q=a%00b", nil))
	if res.Code != http.StatusBadRequest {
		t.Fatalf("NUL query status = %d, want %d", res.Code, http.StatusBadRequest)
	}
}

func TestToolsEndpointServesCategoriesAndDetail(t *testing.T) {
	svc, _ := newTestService(t, fixtureServer(t))
	if _, err := svc.Sync(context.Background()); err != nil {
		t.Fatalf("Sync() error = %v", err)
	}
	mux := newTestMux(svc)

	res := httptest.NewRecorder()
	mux.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/tools/categories", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("categories status = %d; body = %s", res.Code, res.Body.String())
	}
	var cats []Category
	if err := json.Unmarshal(res.Body.Bytes(), &cats); err != nil {
		t.Fatalf("decode categories: %v", err)
	}
	if len(cats) != 4 || cats[0].Slug != "providers" || cats[0].Prefix != "P" || cats[0].Count != 4 {
		t.Fatalf("categories = %+v, want providers/P/4 first of 4", cats)
	}
	if cats[3].Slug != "personal-agents" || cats[3].Name != "Personal AI Agents" || cats[3].Prefix != "PA" || cats[3].SourceFile != "personalagents.md" || cats[3].Count != 3 {
		t.Fatalf("categories[3] = %+v, want personal-agents/Personal AI Agents/PA/personalagents.md/3", cats[3])
	}

	// The literal route wins over the {id} wildcard.
	res = httptest.NewRecorder()
	mux.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/tools/CA-018", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("detail status = %d; body = %s", res.Code, res.Body.String())
	}
	var tool Tool
	if err := json.Unmarshal(res.Body.Bytes(), &tool); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if tool.Name != "Devin" || tool.Category != "coding-agents" {
		t.Fatalf("detail = %+v, want Devin in coding-agents", tool)
	}

	res = httptest.NewRecorder()
	mux.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/tools/pa-001", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("personal detail status = %d; body = %s", res.Code, res.Body.String())
	}
	var personal Tool
	if err := json.Unmarshal(res.Body.Bytes(), &personal); err != nil {
		t.Fatalf("decode personal detail: %v", err)
	}
	if personal.Name != "Meta Muse" || personal.Category != "personal-agents" {
		t.Fatalf("personal detail = %+v, want Meta Muse in personal-agents", personal)
	}

	res = httptest.NewRecorder()
	mux.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/tools/XX-999", nil))
	if res.Code != http.StatusNotFound {
		t.Fatalf("unknown id status = %d, want %d", res.Code, http.StatusNotFound)
	}
}

func TestToolsEndpointEmptyStoreAnswersEmptyPage(t *testing.T) {
	mux := newTestMux(NewService(NewMemoryStore(), nil))

	res := httptest.NewRecorder()
	mux.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/tools", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body = %s", res.Code, http.StatusOK, res.Body.String())
	}
	var page ListResult
	if err := json.Unmarshal(res.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	// The envelope survives an empty catalog: data is [] and never null, and
	// the meta block still reports the page size the server applied.
	if page.Data == nil {
		t.Fatal("data = nil, want an empty non-nil slice")
	}
	if page.Meta != (PageMeta{Page: 1, PerPage: DefaultPerPage}) {
		t.Fatalf("meta = %+v, want page 1 of %d with no rows", page.Meta, DefaultPerPage)
	}

	res = httptest.NewRecorder()
	mux.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/tools/categories", nil))
	var cats []Category
	if err := json.Unmarshal(res.Body.Bytes(), &cats); err != nil {
		t.Fatalf("decode categories: %v", err)
	}
	// The mapping is static: it answers even before the first sync, count 0.
	if len(cats) != 4 || cats[0].Count != 0 {
		t.Fatalf("categories before sync = %+v, want 4 rows with count 0", cats)
	}
}

// TestToolsEndpointSortsGroupsAndPages drives the whole query surface over HTTP:
// the group vocabulary, both sort keys, the page window, and the meta block that
// tells the client how much is left.
func TestToolsEndpointSortsGroupsAndPages(t *testing.T) {
	svc, _ := newTestService(t, fixtureServer(t))
	if _, err := svc.Sync(context.Background()); err != nil {
		t.Fatalf("Sync() error = %v", err)
	}
	mux := newTestMux(svc)

	get := func(target string) ListResult {
		t.Helper()
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, httptest.NewRequest(http.MethodGet, target, nil))
		if res.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d; body = %s", target, res.Code, res.Body.String())
		}
		var page ListResult
		if err := json.Unmarshal(res.Body.Bytes(), &page); err != nil {
			t.Fatalf("GET %s decode: %v", target, err)
		}
		return page
	}

	// The group names the UI sends, next to the older category spelling.
	for _, tc := range []struct {
		target, want string
		total        int
	}{
		{"/tools?group=all&sort=name", "ADE-001,CA-018,CA-001,P-005,P-153,PA-001,CA-054,P-026,P-001,PA-056,PA-003,ADE-012,ADE-048", 13},
		{"/tools?group=provider&sort=name", "P-005,P-153,P-026,P-001", 4},
		{"/tools?group=coding-agent&sort=name", "CA-018,CA-001,CA-054", 3},
		{"/tools?group=ade&sort=name", "ADE-001,ADE-012,ADE-048", 3},
		{"/tools?group=personal-agent&sort=name", "PA-001,PA-056,PA-003", 3},
		{"/tools?category=ca&sort=name", "CA-018,CA-001,CA-054", 3},
	} {
		got := get(tc.target)
		if ids := idsCSV(got.Data); ids != tc.want {
			t.Fatalf("GET %s ids = %s, want %s", tc.target, ids, tc.want)
		}
		if got.Meta.Total != tc.total {
			t.Fatalf("GET %s total = %d, want %d", tc.target, got.Meta.Total, tc.total)
		}
	}

	first := get("/tools?sort=name&per_page=4&page=1")
	if ids := idsCSV(first.Data); ids != "ADE-001,CA-018,CA-001,P-005" {
		t.Fatalf("page 1 ids = %s, want the first 4 by name", ids)
	}
	if first.Meta != (PageMeta{Page: 1, PerPage: 4, Total: 13, TotalPages: 4}) {
		t.Fatalf("page 1 meta = %+v, want 1/4/13/4", first.Meta)
	}

	past := get("/tools?sort=name&per_page=4&page=99")
	if len(past.Data) != 0 {
		t.Fatalf("page 99 ids = %s, want no rows", idsCSV(past.Data))
	}
	if past.Meta != (PageMeta{Page: 99, PerPage: 4, Total: 13, TotalPages: 4}) {
		t.Fatalf("page 99 meta = %+v, want the real total on an empty page", past.Meta)
	}

	// Time added, newest first.
	newest := get("/tools?sort=updated&order=desc&per_page=3")
	if ids := idsCSV(newest.Data); ids != "PA-001,PA-003,PA-056" {
		t.Fatalf("newest first ids = %s, want PA-001,PA-003,PA-056", ids)
	}
}

func TestToolsEndpointFiltersIndonesianCreator(t *testing.T) {
	svc, store := newTestService(t, fixtureServer(t))
	if _, err := svc.Sync(context.Background()); err != nil {
		t.Fatalf("Sync() error = %v", err)
	}
	current, err := store.List(context.Background(), ListFilter{})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	for i := range current {
		if current[i].ID == "P-001" {
			current[i].IndonesianCreator = true
		}
	}
	if _, err := store.Sync(context.Background(), current); err != nil {
		t.Fatalf("seed flagged Sync() error = %v", err)
	}
	mux := newTestMux(svc)

	res := httptest.NewRecorder()
	mux.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/tools?indonesian=true", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("indonesian=true status = %d; body = %s", res.Code, res.Body.String())
	}
	var list ListResult
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if ids := idsCSV(list.Data); ids != "P-001" || list.Meta.Total != 1 {
		t.Fatalf("indonesian=true ids = %s total = %d, want P-001/1", ids, list.Meta.Total)
	}
	if len(list.Data) == 1 && !list.Data[0].IndonesianCreator {
		t.Fatalf("P-001 is_indonesian_creator = false, want true")
	}

	res = httptest.NewRecorder()
	mux.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/tools?indonesian=banana", nil))
	if res.Code != http.StatusBadRequest {
		t.Fatalf("indonesian=banana status = %d, want %d; body = %s", res.Code, http.StatusBadRequest, res.Body.String())
	}
}

// TestToolsEndpointRejectsBadListParams pins the 400s the list endpoint returns
// instead of silently ignoring a parameter it cannot honour.
func TestToolsEndpointRejectsBadListParams(t *testing.T) {
	svc, _ := newTestService(t, fixtureServer(t))
	if _, err := svc.Sync(context.Background()); err != nil {
		t.Fatalf("Sync() error = %v", err)
	}
	mux := newTestMux(svc)

	for _, target := range []string{
		"/tools?group=nope",
		"/tools?sort=price",
		"/tools?sort=name&order=sideways",
		"/tools?page=0",
		"/tools?page=abc",
		"/tools?per_page=0",
		"/tools?per_page=101",
		"/tools?per_page=-1",
	} {
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, httptest.NewRequest(http.MethodGet, target, nil))
		if res.Code != http.StatusBadRequest {
			t.Fatalf("GET %s status = %d, want %d; body = %s", target, res.Code, http.StatusBadRequest, res.Body.String())
		}
	}
}
