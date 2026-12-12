package tools

import (
	"context"
	"slices"
	"sort"
	"strings"
	"sync"
)

type MemoryStore struct {
	mu    sync.RWMutex
	tools []Tool
	index map[string]int
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{index: map[string]int{}}
}

func (m *MemoryStore) Sync(_ context.Context, tools []Tool) (SyncResult, error) {
	next := dedupeTools(tools)

	m.mu.Lock()
	defer m.mu.Unlock()

	for i := range next {
		if oldPos, existed := m.index[next[i].ID]; existed {
			next[i].IndonesianCreator = next[i].IndonesianCreator || m.tools[oldPos].IndonesianCreator
		}
	}

	res := SyncResult{Total: len(next)}
	nextIndex := make(map[string]int, len(next))
	for pos, tool := range next {
		nextIndex[tool.ID] = pos
		oldPos, existed := m.index[tool.ID]
		switch {
		case !existed:
			res.Inserted++
		case oldPos != pos || !storedToolEqual(m.tools[oldPos], tool):
			res.Updated++
		default:
			res.Unchanged++
		}
	}
	for id := range m.index {
		if _, kept := nextIndex[id]; !kept {
			res.Deleted++
		}
	}

	m.tools = next
	m.index = nextIndex
	return res, nil
}

func (m *MemoryStore) List(_ context.Context, filter ListFilter) ([]Tool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]Tool, 0, len(m.tools))
	for _, tool := range m.tools {
		if filter.Category != "" && tool.Category != filter.Category {
			continue
		}
		if filter.Query != "" && !toolMatchesQuery(tool, filter.Query) {
			continue
		}
		if filter.IndonesianOnly && !tool.IndonesianCreator {
			continue
		}
		out = append(out, cloneStoredTool(tool))
	}
	sortTools(out, filter.Sort, filter.Order)
	return out, nil
}

func (m *MemoryStore) Get(_ context.Context, id string) (Tool, error) {
	id = strings.ToUpper(strings.TrimSpace(id))

	m.mu.RLock()
	defer m.mu.RUnlock()

	i, ok := m.index[id]
	if !ok {
		return Tool{}, ErrNotFound
	}
	return cloneStoredTool(m.tools[i]), nil
}

func dedupeTools(in []Tool) []Tool {
	out := make([]Tool, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, tool := range in {
		if _, dup := seen[tool.ID]; dup {
			continue
		}
		seen[tool.ID] = struct{}{}
		out = append(out, cloneStoredTool(tool))
	}
	return out
}

func cloneStoredTool(t Tool) Tool {
	out := t
	out.Votes = 0
	out.Voted = false
	if t.TopUp != nil {
		v := *t.TopUp
		out.TopUp = &v
	}
	if t.Subscribe != nil {
		v := *t.Subscribe
		out.Subscribe = &v
	}
	if len(t.AIFeatures) == 0 {
		out.AIFeatures = nil
	} else {
		out.AIFeatures = append([]string(nil), t.AIFeatures...)
	}
	return out
}

func storedToolEqual(a, b Tool) bool {
	return a.ID == b.ID &&
		a.Category == b.Category &&
		a.Name == b.Name &&
		a.Website == b.Website &&
		a.WebsiteLabel == b.WebsiteLabel &&
		a.Status == b.Status &&
		a.Updated == b.Updated &&
		a.IndonesianCreator == b.IndonesianCreator &&
		boolPtrEqual(a.TopUp, b.TopUp) &&
		boolPtrEqual(a.Subscribe, b.Subscribe) &&
		a.MinSpend == b.MinSpend &&
		slices.Equal(a.AIFeatures, b.AIFeatures)
}

func boolPtrEqual(a, b *bool) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// Space-joined haystack matches the original browser search so queries can span
// adjacent fields (name, website label, status, minimum spend, ADE features).
func toolMatchesQuery(tool Tool, needle string) bool {
	needle = strings.ToLower(strings.TrimSpace(needle))
	if needle == "" {
		return true
	}
	fields := make([]string, 0, 4+len(tool.AIFeatures))
	fields = append(fields, tool.Name, tool.WebsiteLabel, tool.Status, tool.MinSpend)
	fields = append(fields, tool.AIFeatures...)
	return strings.Contains(strings.ToLower(strings.Join(fields, " ")), needle)
}

// Ties always break by ID ascending in both directions so pagination boundaries
// stay stable.
func sortTools(rows []Tool, by, order string) {
	if by == "" {
		return
	}
	desc := order == OrderDesc
	sort.SliceStable(rows, func(i, j int) bool {
		cmp := compareToolKey(rows[i], rows[j], by)
		if cmp == 0 {
			return rows[i].ID < rows[j].ID
		}
		if desc {
			return cmp > 0
		}
		return cmp < 0
	})
}

func compareToolKey(a, b Tool, by string) int {
	if by == SortUpdated {
		return strings.Compare(a.Updated, b.Updated)
	}
	return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
}
