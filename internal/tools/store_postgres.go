package tools

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const toolsSelectColumns = `
	id, category, name, website, website_label,
	status, updated, top_up, subscribe, min_spend,
	array_to_json(ai_features)::text, is_indonesian_creator
`

type PostgresStore struct {
	db *sql.DB
}

var (
	_ Store = (*PostgresStore)(nil)
	_ Store = (*MemoryStore)(nil)
)

func NewPostgresStore(db *sql.DB) *PostgresStore {
	if db == nil {
		panic("tools: nil DB")
	}
	return &PostgresStore{db: db}
}

type toolSyncRow struct {
	ID           string   `json:"id"`
	Category     string   `json:"category"`
	Position     int      `json:"position"`
	Name         string   `json:"name"`
	Website      string   `json:"website"`
	WebsiteLabel string   `json:"website_label"`
	Status       string   `json:"status"`
	Updated      string   `json:"updated"`
	TopUp        *bool    `json:"top_up"`
	Subscribe    *bool    `json:"subscribe"`
	MinSpend     string   `json:"min_spend"`
	AIFeatures   []string `json:"ai_features"`
}

func buildSyncPayload(tools []Tool) ([]byte, []string, error) {
	deduped := dedupeTools(tools)
	rows := make([]toolSyncRow, len(deduped))
	ids := make([]string, len(deduped))
	for i, tool := range deduped {
		ids[i] = tool.ID
		rows[i] = toolSyncRow{
			ID:           tool.ID,
			Category:     tool.Category,
			Position:     i,
			Name:         tool.Name,
			Website:      tool.Website,
			WebsiteLabel: tool.WebsiteLabel,
			Status:       tool.Status,
			Updated:      tool.Updated,
			TopUp:        tool.TopUp,
			Subscribe:    tool.Subscribe,
			MinSpend:     tool.MinSpend,
			AIFeatures:   tool.AIFeatures,
		}
	}
	payload, err := json.Marshal(rows)
	if err != nil {
		return nil, nil, fmt.Errorf("tools: marshal sync payload: %w", err)
	}
	return payload, ids, nil
}

func (s *PostgresStore) Sync(ctx context.Context, tools []Tool) (SyncResult, error) {
	payload, ids, err := buildSyncPayload(tools)
	if err != nil {
		return SyncResult{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return SyncResult{}, fmt.Errorf("tools: sync begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(738291045)`); err != nil {
		return SyncResult{}, fmt.Errorf("tools: sync lock: %w", err)
	}

	res := SyncResult{Total: len(ids)}
	if len(ids) > 0 {
		inserted, updated, err := upsertSyncRows(ctx, tx, string(payload))
		if err != nil {
			return SyncResult{}, err
		}
		res.Inserted = inserted
		res.Updated = updated
		res.Unchanged = res.Total - res.Inserted - res.Updated
	}

	deleted, err := deleteStaleTools(ctx, tx, ids)
	if err != nil {
		return SyncResult{}, err
	}
	res.Deleted = deleted

	if err := tx.Commit(); err != nil {
		return SyncResult{}, fmt.Errorf("tools: sync commit: %w", err)
	}
	return res, nil
}

// RETURNING (xmax = 0) distinguishes inserted rows from ON CONFLICT updates.
// The IS DISTINCT FROM guard skips unchanged rows so updated_at stays intact.
// is_indonesian_creator is excluded on purpose so the daily sync never
// overwrites the curated database flag.
func upsertSyncRows(ctx context.Context, tx *sql.Tx, payloadJSON string) (inserted, updated int, err error) {
	rows, err := tx.QueryContext(ctx, `
		INSERT INTO tools (
			id, category, position, name, website, website_label,
			status, updated, top_up, subscribe, min_spend, ai_features
		)
		SELECT
			id, category, position, name, website, website_label,
			status, updated, top_up, subscribe, min_spend, ai_features
		FROM jsonb_to_recordset($1::jsonb) AS x(
			id TEXT,
			category TEXT,
			position INTEGER,
			name TEXT,
			website TEXT,
			website_label TEXT,
			status TEXT,
			updated TEXT,
			top_up BOOLEAN,
			subscribe BOOLEAN,
			min_spend TEXT,
			ai_features TEXT[]
		)
		ON CONFLICT (id) DO UPDATE SET
			category      = EXCLUDED.category,
			position      = EXCLUDED.position,
			name          = EXCLUDED.name,
			website       = EXCLUDED.website,
			website_label = EXCLUDED.website_label,
			status        = EXCLUDED.status,
			updated       = EXCLUDED.updated,
			top_up        = EXCLUDED.top_up,
			subscribe     = EXCLUDED.subscribe,
			min_spend     = EXCLUDED.min_spend,
			ai_features   = EXCLUDED.ai_features
		WHERE (
			tools.category, tools.position, tools.name, tools.website, tools.website_label,
			tools.status, tools.updated, tools.top_up, tools.subscribe, tools.min_spend, tools.ai_features
		) IS DISTINCT FROM (
			EXCLUDED.category, EXCLUDED.position, EXCLUDED.name, EXCLUDED.website, EXCLUDED.website_label,
			EXCLUDED.status, EXCLUDED.updated, EXCLUDED.top_up, EXCLUDED.subscribe, EXCLUDED.min_spend, EXCLUDED.ai_features
		)
		RETURNING (xmax = 0) AS inserted
	`, payloadJSON)
	if err != nil {
		return 0, 0, fmt.Errorf("tools: sync upsert: %w", err)
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var wasInserted bool
		if err := rows.Scan(&wasInserted); err != nil {
			return 0, 0, fmt.Errorf("tools: sync upsert scan: %w", err)
		}
		if wasInserted {
			inserted++
		} else {
			updated++
		}
	}
	if err := rows.Err(); err != nil {
		return 0, 0, fmt.Errorf("tools: sync upsert rows: %w", err)
	}
	return inserted, updated, nil
}

func deleteStaleTools(ctx context.Context, tx *sql.Tx, keepIDs []string) (int, error) {
	var (
		res sql.Result
		err error
	)
	if len(keepIDs) == 0 {
		res, err = tx.ExecContext(ctx, `DELETE FROM tools`)
	} else {
		res, err = tx.ExecContext(ctx, `DELETE FROM tools WHERE NOT (id = ANY($1::text[]))`, keepIDs)
	}
	if err != nil {
		return 0, fmt.Errorf("tools: sync delete: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("tools: sync delete rows: %w", err)
	}
	return int(affected), nil
}

func (s *PostgresStore) List(ctx context.Context, filter ListFilter) ([]Tool, error) {
	where, args := toolsWhere(filter)
	orderBy := toolsOrderBy(filter.Sort, filter.Order)

	rows, err := s.db.QueryContext(ctx, `
		SELECT `+toolsSelectColumns+`
		FROM tools
		WHERE `+where+`
		ORDER BY `+orderBy,
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("tools: list query: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := []Tool{}
	for rows.Next() {
		tool, err := scanTool(rows)
		if err != nil {
			return nil, fmt.Errorf("tools: list scan: %w", err)
		}
		out = append(out, tool)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("tools: list rows: %w", err)
	}
	return out, nil
}

func (s *PostgresStore) Get(ctx context.Context, id string) (Tool, error) {
	id = strings.ToUpper(strings.TrimSpace(id))
	if id == "" {
		return Tool{}, ErrNotFound
	}
	row := s.db.QueryRowContext(ctx, `
		SELECT `+toolsSelectColumns+`
		FROM tools
		WHERE id = $1
	`, id)
	tool, err := scanTool(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Tool{}, ErrNotFound
		}
		return Tool{}, fmt.Errorf("tools: get: %w", err)
	}
	return tool, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanTool(scanner rowScanner) (Tool, error) {
	var (
		tool         Tool
		topUp        sql.NullBool
		subscribe    sql.NullBool
		featuresJSON sql.NullString
	)
	if err := scanner.Scan(
		&tool.ID,
		&tool.Category,
		&tool.Name,
		&tool.Website,
		&tool.WebsiteLabel,
		&tool.Status,
		&tool.Updated,
		&topUp,
		&subscribe,
		&tool.MinSpend,
		&featuresJSON,
		&tool.IndonesianCreator,
	); err != nil {
		return Tool{}, err
	}
	if topUp.Valid {
		v := topUp.Bool
		tool.TopUp = &v
	}
	if subscribe.Valid {
		v := subscribe.Bool
		tool.Subscribe = &v
	}
	if featuresJSON.Valid {
		var features []string
		if err := json.Unmarshal([]byte(featuresJSON.String), &features); err != nil {
			return Tool{}, fmt.Errorf("decode ai_features: %w", err)
		}
		if len(features) > 0 {
			tool.AIFeatures = features
		}
	}
	return tool, nil
}

func toolsWhere(filter ListFilter) (string, []any) {
	conds := []string{}
	args := []any{}
	if filter.Category != "" {
		args = append(args, filter.Category)
		conds = append(conds, fmt.Sprintf("category = $%d", len(args)))
	}
	if filter.IndonesianOnly {
		conds = append(conds, `is_indonesian_creator = TRUE`)
	}
	if q := strings.TrimSpace(filter.Query); q != "" {
		args = append(args, "%"+escapeLikePattern(q)+"%")
		conds = append(conds, fmt.Sprintf(
			`concat_ws(' ', name, website_label, status, min_spend, COALESCE(array_to_string(ai_features, ' '), '')) ILIKE $%d ESCAPE '\'`,
			len(args),
		))
	}
	if len(conds) == 0 {
		return "TRUE", args
	}
	return strings.Join(conds, " AND "), args
}

// COLLATE "C" keeps bytewise ordering identical to Go strings.Compare across
// database locales.
func toolsOrderBy(sortBy, order string) string {
	dir := "ASC"
	if order == OrderDesc {
		dir = "DESC"
	}
	switch sortBy {
	case SortName:
		return `LOWER(name) COLLATE "C" ` + dir + `, id COLLATE "C" ASC`
	case SortUpdated:
		return `updated COLLATE "C" ` + dir + `, id COLLATE "C" ASC`
	default:
		return `position ASC, id COLLATE "C" ASC`
	}
}

func escapeLikePattern(query string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(query)
}
