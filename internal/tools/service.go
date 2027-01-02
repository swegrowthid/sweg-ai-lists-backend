package tools

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	defaultRawBase  = "https://raw.githubusercontent.com/swegrowthid/tools-ai-swe-growth/main"
	defaultPageBase = "https://github.com/swegrowthid/tools-ai-swe-growth/blob/main"
	maxFileBytes    = 1 << 20
	fetchTimeout    = 20 * time.Second
	userAgent       = "sweg-ai-lists-backend (+https://github.com/swegrowthid/sweg-ai-lists-backend)"
)

type Store interface {
	Sync(ctx context.Context, tools []Tool) (SyncResult, error)
	List(ctx context.Context, filter ListFilter) ([]Tool, error)
	Get(ctx context.Context, id string) (Tool, error)
}

type source struct {
	rawBase  string
	localDir string
	pageBase string
	client   *http.Client
}

type Service struct {
	store  Store
	votes  VoteStore
	source source
}

func NewService(store Store, votes VoteStore) *Service {
	return NewServiceWithSource(store, votes, "")
}

// NewServiceWithSource accepts an empty string (default GitHub raw base), an
// http:// or https:// base URL, or a local directory path containing the three
// markdown files.
func NewServiceWithSource(store Store, votes VoteStore, rawSource string) *Service {
	if store == nil {
		panic("tools: nil Store")
	}
	if votes == nil {
		votes = NewMemoryVoteStore()
	}
	src := source{
		pageBase: defaultPageBase,
		client:   &http.Client{Timeout: fetchTimeout},
	}
	trimmed := strings.TrimSpace(rawSource)
	switch {
	case trimmed == "":
		src.rawBase = defaultRawBase
	case isHTTPURL(trimmed):
		src.rawBase = strings.TrimRight(trimmed, "/")
	default:
		src.localDir = trimmed
	}
	return &Service{store: store, votes: votes, source: src}
}

func isHTTPURL(s string) bool {
	lower := strings.ToLower(s)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

func (s *Service) List(ctx context.Context, filter ListFilter) (ListResult, error) {
	return s.ListFor(ctx, filter, "")
}

func (s *Service) ListFor(ctx context.Context, filter ListFilter, viewerID string) (ListResult, error) {
	if strings.ContainsRune(filter.Query, 0) || strings.ContainsRune(filter.Category, 0) {
		return ListResult{}, ErrInvalidInput
	}
	slug, ok := resolveCategory(filter.Category)
	if !ok {
		return ListResult{}, ErrUnknownCategory
	}
	filter.Category = slug
	if err := normalizeListOptions(&filter); err != nil {
		return ListResult{}, err
	}
	filter.Query = strings.ToLower(strings.TrimSpace(filter.Query))

	// Store holds no vote state, so sort=votes runs after vote enrichment.
	sortVotes := filter.Sort == SortVotes
	storeFilter := filter
	if sortVotes {
		storeFilter.Sort = ""
		storeFilter.Order = ""
	}

	rows, err := s.store.List(ctx, storeFilter)
	if err != nil {
		return ListResult{}, err
	}
	if len(rows) > 0 {
		sums, err := s.voteStore().Summaries(ctx, viewerID, toolIDsOf(rows))
		if err != nil {
			return ListResult{}, err
		}
		for i := range rows {
			if sum, ok := sums[rows[i].ID]; ok {
				rows[i].Votes = sum.Votes
				rows[i].Voted = sum.Voted
			}
		}
	}
	if sortVotes {
		sortVoteRows(rows, filter.Order)
	}
	return pageRows(rows, filter.Page, filter.PerPage), nil
}

func (s *Service) Get(ctx context.Context, id string) (Tool, error) {
	return s.GetFor(ctx, id, "")
}

func (s *Service) GetFor(ctx context.Context, id, viewerID string) (Tool, error) {
	id = strings.ToUpper(strings.TrimSpace(id))
	if id == "" || strings.ContainsRune(id, 0) {
		return Tool{}, ErrNotFound
	}
	tool, err := s.store.Get(ctx, id)
	if err != nil {
		return Tool{}, err
	}
	sums, err := s.voteStore().Summaries(ctx, viewerID, []string{tool.ID})
	if err != nil {
		return Tool{}, err
	}
	if sum, ok := sums[tool.ID]; ok {
		tool.Votes = sum.Votes
		tool.Voted = sum.Voted
	}
	return tool, nil
}

func (s *Service) Vote(ctx context.Context, userID, toolID string) (VoteResult, bool, error) {
	if strings.TrimSpace(userID) == "" || strings.ContainsRune(userID, 0) {
		return VoteResult{}, false, ErrInvalidInput
	}
	toolID = strings.ToUpper(strings.TrimSpace(toolID))
	if toolID == "" || strings.ContainsRune(toolID, 0) {
		return VoteResult{}, false, ErrNotFound
	}
	if _, err := s.store.Get(ctx, toolID); err != nil {
		return VoteResult{}, false, err
	}
	created, err := s.voteStore().Add(ctx, userID, toolID)
	if err != nil {
		return VoteResult{}, false, err
	}
	return s.voteResult(ctx, userID, toolID, true), created, nil
}

func (s *Service) Unvote(ctx context.Context, userID, toolID string) (VoteResult, error) {
	if strings.TrimSpace(userID) == "" || strings.ContainsRune(userID, 0) {
		return VoteResult{}, ErrInvalidInput
	}
	toolID = strings.ToUpper(strings.TrimSpace(toolID))
	if toolID == "" || strings.ContainsRune(toolID, 0) {
		return VoteResult{}, ErrNotFound
	}
	if _, err := s.store.Get(ctx, toolID); err != nil {
		return VoteResult{}, err
	}
	if _, err := s.voteStore().Remove(ctx, userID, toolID); err != nil {
		return VoteResult{}, err
	}
	return s.voteResult(ctx, userID, toolID, false), nil
}

func (s *Service) voteResult(ctx context.Context, userID, toolID string, fallbackVoted bool) VoteResult {
	result := VoteResult{ToolID: toolID, Voted: fallbackVoted}
	sums, err := s.voteStore().Summaries(ctx, userID, []string{toolID})
	if err != nil {
		return result
	}
	if sum, ok := sums[toolID]; ok {
		result.Votes = sum.Votes
		result.Voted = sum.Voted
	}
	return result
}

func (s *Service) voteStore() VoteStore {
	if s.votes == nil {
		s.votes = NewMemoryVoteStore()
	}
	return s.votes
}

func toolIDsOf(rows []Tool) []string {
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids
}

func sortVoteRows(rows []Tool, order string) {
	desc := order != OrderAsc
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Votes != rows[j].Votes {
			if desc {
				return rows[i].Votes > rows[j].Votes
			}
			return rows[i].Votes < rows[j].Votes
		}
		return rows[i].ID < rows[j].ID
	})
}

func (s *Service) Categories(ctx context.Context) ([]Category, error) {
	all, err := s.store.List(ctx, ListFilter{})
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, tool := range all {
		counts[tool.Category]++
	}
	out := make([]Category, 0, len(categories))
	for _, def := range categories {
		out = append(out, Category{
			Slug:       def.slug,
			Name:       def.name,
			Prefix:     def.prefix,
			SourceFile: def.file,
			SourceURL:  s.source.pageBase + "/" + def.file,
			Count:      counts[def.slug],
		})
	}
	return out, nil
}

// Sync loads all source markdown files before writing so any fetch or parse
// failure leaves the existing catalog untouched.
func (s *Service) Sync(ctx context.Context) (SyncResult, error) {
	all := []Tool{}
	for _, cat := range categories {
		parsed, err := s.loadFile(ctx, cat)
		if err != nil {
			return SyncResult{}, err
		}
		all = append(all, parsed...)
	}
	res, err := s.store.Sync(ctx, all)
	if err != nil {
		return SyncResult{}, fmt.Errorf("tools: sync: %w", err)
	}
	return res, nil
}

func (s *Service) loadFile(ctx context.Context, cat categoryDef) ([]Tool, error) {
	if s.source.localDir != "" {
		return s.readLocalFile(ctx, cat)
	}
	return s.fetchFile(ctx, cat)
}

func (s *Service) readLocalFile(ctx context.Context, cat categoryDef) ([]Tool, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("tools: read %s: %w", cat.file, err)
	}
	f, err := os.Open(filepath.Join(s.source.localDir, cat.file))
	if err != nil {
		return nil, fmt.Errorf("tools: read %s: %w", cat.file, err)
	}
	defer func() { _ = f.Close() }()

	body, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("tools: read %s: %w", cat.file, err)
	}
	return parseSourceBytes(body, cat)
}

func (s *Service) fetchFile(ctx context.Context, cat categoryDef) ([]Tool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.source.rawBase+"/"+cat.file, nil)
	if err != nil {
		return nil, fmt.Errorf("tools: build %s request: %w", cat.file, err)
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := s.source.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("tools: fetch %s: %w", cat.file, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tools: fetch %s: status %d", cat.file, resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("tools: read %s: %w", cat.file, err)
	}
	return parseSourceBytes(body, cat)
}

func parseSourceBytes(body []byte, cat categoryDef) ([]Tool, error) {
	if len(body) > maxFileBytes {
		return nil, fmt.Errorf("tools: %s exceeds the size limit", cat.file)
	}
	if !utf8.Valid(body) {
		return nil, fmt.Errorf("tools: %s is not valid utf-8", cat.file)
	}
	return parseTools(bytes.NewReader(body), cat)
}

func resolveCategory(raw string) (string, bool) {
	raw = strings.ToLower(strings.TrimSpace(raw))
	switch raw {
	case "", "all":
		return "", true
	case "provider":
		return "providers", true
	case "coding-agent", "coding_agent", "coding agent":
		return "coding-agents", true
	case "personal-agent", "personal_agent", "personal agent":
		return "personal-agents", true
	}
	for _, def := range categories {
		if raw == def.slug || raw == strings.ToLower(def.prefix) {
			return def.slug, true
		}
	}
	return "", false
}

func normalizeListOptions(filter *ListFilter) error {
	switch filter.Sort {
	case "":
		filter.Order = ""
	case SortName, SortUpdated:
		if filter.Order == "" {
			filter.Order = OrderAsc
		}
		if filter.Order != OrderAsc && filter.Order != OrderDesc {
			return ErrInvalidInput
		}
	case SortVotes:
		if filter.Order == "" {
			filter.Order = OrderDesc
		}
		if filter.Order != OrderAsc && filter.Order != OrderDesc {
			return ErrInvalidInput
		}
	default:
		return ErrInvalidInput
	}

	if filter.Page == 0 {
		filter.Page = 1
	}
	if filter.Page < 1 {
		return ErrInvalidInput
	}
	if filter.PerPage == 0 {
		filter.PerPage = DefaultPerPage
	}
	if filter.PerPage < 1 || filter.PerPage > MaxPerPage {
		return ErrInvalidInput
	}
	return nil
}

func pageRows(rows []Tool, page, perPage int) ListResult {
	total := len(rows)
	meta := PageMeta{
		Page:       page,
		PerPage:    perPage,
		Total:      total,
		TotalPages: (total + perPage - 1) / perPage,
	}
	if page > meta.TotalPages {
		return ListResult{Data: []Tool{}, Meta: meta}
	}
	start := (page - 1) * perPage
	end := start + perPage
	if end > total {
		end = total
	}
	return ListResult{Data: rows[start:end], Meta: meta}
}
