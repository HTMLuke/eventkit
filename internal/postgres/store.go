package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"

	"eventkit/internal/domain"
	"eventkit/internal/repository"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrations embed.FS

type Store struct {
	db *pgxpool.Pool
}

var _ repository.Store = (*Store)(nil)

func New(ctx context.Context, databaseURL string) (*Store, error) {
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database URL: %w", err)
	}
	config.MaxConns = 10
	config.MinConns = 1
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("create database pool: %w", err)
	}
	if err := db.Ping(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("connect to database: %w", err)
	}
	store := &Store{db: db}
	if err := store.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) Close() {
	s.db.Close()
}

func (s *Store) migrate(ctx context.Context) error {
	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		return fmt.Errorf("read database migrations: %w", err)
	}
	if _, err := s.db.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`); err != nil {
		return fmt.Errorf("create migration table: %w", err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		if err := s.applyMigration(ctx, entry); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) applyMigration(ctx context.Context, entry fs.DirEntry) error {
	migration, err := migrations.ReadFile("migrations/" + entry.Name())
	if err != nil {
		return fmt.Errorf("read migration %s: %w", entry.Name(), err)
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin migration %s: %w", entry.Name(), err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(2026121201)`); err != nil {
		return fmt.Errorf("lock migration %s: %w", entry.Name(), err)
	}
	var applied bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)`, entry.Name()).Scan(&applied); err != nil {
		return fmt.Errorf("check migration %s: %w", entry.Name(), err)
	}
	if applied {
		return tx.Commit(ctx)
	}
	if _, err := tx.Exec(ctx, string(migration)); err != nil {
		return fmt.Errorf("apply migration %s: %w", entry.Name(), err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, entry.Name()); err != nil {
		return fmt.Errorf("record migration %s: %w", entry.Name(), err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit migration %s: %w", entry.Name(), err)
	}
	return nil
}

func (s *Store) ListMaterials(ctx context.Context) ([]domain.Material, error) {
	rows, err := s.db.Query(ctx, `
		SELECT m.id::text, m.sku, m.name, m.category, COALESCE(t.id::text, ''), COALESCE(t.name, ''),
		       m.total_quantity,
		       GREATEST(0, m.total_quantity - COALESCE(SUM(pl.quantity) FILTER (
		           WHERE e.starts_on <= CURRENT_DATE AND e.ends_on >= CURRENT_DATE
		             AND e.status = 'confirmed'
		       ), 0))::int AS available_now,
		       m.daily_rate_cents, (m.picture_data IS NOT NULL) AS has_picture, m.created_at
		FROM materials m
		LEFT JOIN material_tags t ON t.id = m.tag_id
		LEFT JOIN packing_list_lines pl ON pl.material_id = m.id
		LEFT JOIN events e ON e.id = pl.event_id
		GROUP BY m.id, t.id, t.name
		ORDER BY m.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	materials := make([]domain.Material, 0)
	for rows.Next() {
		var item domain.Material
		if err := rows.Scan(&item.ID, &item.SKU, &item.Name, &item.Category, &item.TagID, &item.Tag, &item.TotalQuantity, &item.AvailableNow, &item.DailyRateCents, &item.HasPicture, &item.CreatedAt); err != nil {
			return nil, err
		}
		materials = append(materials, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	caseRows, err := s.db.Query(ctx, `
		SELECT cm.material_id::text, c.id::text, c.number, c.name, cm.quantity, c.created_at
		FROM case_materials cm
		JOIN cases c ON c.id = cm.case_id
		ORDER BY c.number
	`)
	if err != nil {
		return nil, err
	}
	defer caseRows.Close()
	casesByMaterial := make(map[string][]domain.Case)
	for caseRows.Next() {
		var materialID string
		var c domain.Case
		if err := caseRows.Scan(&materialID, &c.ID, &c.Number, &c.Name, &c.Quantity, &c.CreatedAt); err != nil {
			return nil, err
		}
		casesByMaterial[materialID] = append(casesByMaterial[materialID], c)
	}
	if err := caseRows.Err(); err != nil {
		return nil, err
	}
	for i := range materials {
		if list, ok := casesByMaterial[materials[i].ID]; ok {
			materials[i].Cases = list
		}
	}
	return materials, nil
}

func (s *Store) CreateMaterial(ctx context.Context, item domain.Material) (domain.Material, error) {
	err := s.db.QueryRow(ctx, `
		INSERT INTO materials (sku, name, category, tag_id, total_quantity, daily_rate_cents)
		VALUES ($1, $2, $3, NULLIF($4, '')::uuid, $5, $6)
		RETURNING id::text, created_at`,
		item.SKU, item.Name, item.Category, item.TagID, item.TotalQuantity, item.DailyRateCents,
	).Scan(&item.ID, &item.CreatedAt)
	if err != nil {
		return domain.Material{}, fmt.Errorf("create material: %w", err)
	}
	item.AvailableNow = item.TotalQuantity
	if item.TagID != "" {
		if err := s.db.QueryRow(ctx, `SELECT name FROM material_tags WHERE id = $1`, item.TagID).Scan(&item.Tag); err != nil {
			return domain.Material{}, fmt.Errorf("load material tag: %w", err)
		}
	}
	return item, nil
}

func (s *Store) UpdateMaterial(ctx context.Context, id string, item domain.Material) (domain.Material, error) {
	err := s.db.QueryRow(ctx, `
		UPDATE materials
		SET sku = $2, name = $3, category = $4, tag_id = NULLIF($5, '')::uuid, total_quantity = $6, daily_rate_cents = $7
		WHERE id = $1
		RETURNING id::text, created_at, (picture_data IS NOT NULL)`,
		id, item.SKU, item.Name, item.Category, item.TagID, item.TotalQuantity, item.DailyRateCents,
	).Scan(&item.ID, &item.CreatedAt, &item.HasPicture)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Material{}, domain.ErrNotFound
		}
		return domain.Material{}, fmt.Errorf("update material: %w", err)
	}
	if item.TagID != "" {
		if err := s.db.QueryRow(ctx, `SELECT name FROM material_tags WHERE id = $1`, item.TagID).Scan(&item.Tag); err != nil {
			return domain.Material{}, fmt.Errorf("load material tag: %w", err)
		}
	}
	return item, nil
}

func (s *Store) DeleteMaterial(ctx context.Context, id string) error {
	commandTag, err := s.db.Exec(ctx, `
		DELETE FROM materials
		WHERE id = $1
		  AND NOT EXISTS (
		      SELECT 1 FROM packing_list_lines WHERE material_id = $1
		  )`, id)
	if err != nil {
		var postgresError *pgconn.PgError
		if errors.As(err, &postgresError) && postgresError.Code == "23503" {
			return domain.ErrInUse
		}
		return err
	}
	if commandTag.RowsAffected() > 0 {
		return nil
	}

	var exists, inUse bool
	if err := s.db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM materials WHERE id = $1),
		       EXISTS (SELECT 1 FROM packing_list_lines WHERE material_id = $1)`, id,
	).Scan(&exists, &inUse); err != nil {
		return err
	}
	if !exists {
		return domain.ErrNotFound
	}
	if inUse {
		return domain.ErrInUse
	}
	return domain.ErrNotFound
}

func (s *Store) ListTags(ctx context.Context) ([]domain.Tag, error) {
	rows, err := s.db.Query(ctx, `SELECT id::text, name, created_at FROM material_tags ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tags := make([]domain.Tag, 0)
	for rows.Next() {
		var tag domain.Tag
		if err := rows.Scan(&tag.ID, &tag.Name, &tag.CreatedAt); err != nil {
			return nil, err
		}
		tags = append(tags, tag)
	}
	return tags, rows.Err()
}

func (s *Store) ListCases(ctx context.Context) ([]domain.Case, error) {
	rows, err := s.db.Query(ctx, `SELECT id::text, number, name, created_at FROM cases ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cases := make([]domain.Case, 0)
	for rows.Next() {
		var c domain.Case
		if err := rows.Scan(&c.ID, &c.Number, &c.Name, &c.CreatedAt); err != nil {
			return nil, err
		}
		cases = append(cases, c)
	}
	return cases, rows.Err()
}

func (s *Store) CreateCase(ctx context.Context, number, name string) (domain.Case, error) {
	var c domain.Case
	err := s.db.QueryRow(ctx,
		`INSERT INTO cases (number, name) VALUES ($1, $2) ON CONFLICT (number) DO NOTHING RETURNING id::text, number, name, created_at`,
		number, name,
	).Scan(&c.ID, &c.Number, &c.Name, &c.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Case{}, domain.ErrAlreadyExists
	}
	if err != nil {
		return domain.Case{}, fmt.Errorf("create case: %w", err)
	}
	return c, nil
}

func (s *Store) UpdateCase(ctx context.Context, id, name string) (domain.Case, error) {
	var c domain.Case
	err := s.db.QueryRow(ctx,
		`UPDATE cases SET name = $2 WHERE id = $1::uuid RETURNING id::text, number, name, created_at`,
		id, name,
	).Scan(&c.ID, &c.Number, &c.Name, &c.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Case{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Case{}, fmt.Errorf("update case: %w", err)
	}
	return c, nil
}

func (s *Store) DeleteCase(ctx context.Context, id string) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM cases WHERE id = $1::uuid`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ListCaseMaterials(ctx context.Context, caseID string) ([]domain.CaseMaterial, error) {
	rows, err := s.db.Query(ctx, `
		SELECT cm.id::text, cm.case_id::text, cm.material_id::text, m.name, cm.quantity
		FROM case_materials cm
		JOIN materials m ON m.id = cm.material_id
		WHERE cm.case_id = $1::uuid
		ORDER BY m.name
	`, caseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.CaseMaterial, 0)
	for rows.Next() {
		var item domain.CaseMaterial
		if err := rows.Scan(&item.ID, &item.CaseID, &item.MaterialID, &item.MaterialName, &item.Quantity); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) AddCaseMaterial(ctx context.Context, caseID, materialID string, quantity int, transfers []domain.CaseTransferSource) (domain.CaseMaterial, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.CaseMaterial{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var totalQuantity int
	if err := tx.QueryRow(ctx, `SELECT total_quantity FROM materials WHERE id = $1::uuid`, materialID).Scan(&totalQuantity); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.CaseMaterial{}, domain.ErrNotFound
		}
		return domain.CaseMaterial{}, fmt.Errorf("load material stock: %w", err)
	}

	var totalInCases int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(quantity), 0) FROM case_materials WHERE material_id = $1::uuid`, materialID).Scan(&totalInCases); err != nil {
		return domain.CaseMaterial{}, fmt.Errorf("sum case stock: %w", err)
	}
	unassigned := totalQuantity - totalInCases

	transferTotal := 0
	for _, t := range transfers {
		if t.Quantity <= 0 || t.CaseID == "" || t.CaseID == caseID {
			continue
		}
		var srcQty int
		err := tx.QueryRow(ctx, `SELECT quantity FROM case_materials WHERE case_id = $1::uuid AND material_id = $2::uuid`, t.CaseID, materialID).Scan(&srcQty)
		if errors.Is(err, pgx.ErrNoRows) || srcQty < t.Quantity {
			return domain.CaseMaterial{}, fmt.Errorf("%w: source case does not have %d units", domain.ErrInvalidInput, t.Quantity)
		}
		if err != nil {
			return domain.CaseMaterial{}, fmt.Errorf("check source case: %w", err)
		}
		if srcQty == t.Quantity {
			if _, err := tx.Exec(ctx, `DELETE FROM case_materials WHERE case_id = $1::uuid AND material_id = $2::uuid`, t.CaseID, materialID); err != nil {
				return domain.CaseMaterial{}, fmt.Errorf("delete source case material: %w", err)
			}
		} else {
			if _, err := tx.Exec(ctx, `UPDATE case_materials SET quantity = quantity - $3 WHERE case_id = $1::uuid AND material_id = $2::uuid`, t.CaseID, materialID, t.Quantity); err != nil {
				return domain.CaseMaterial{}, fmt.Errorf("decrement source case material: %w", err)
			}
		}
		transferTotal += t.Quantity
	}

	if quantity > unassigned+transferTotal {
		return domain.CaseMaterial{}, fmt.Errorf("%w: only %d unassigned units available (need %d)", domain.ErrInvalidInput, unassigned, quantity)
	}

	var item domain.CaseMaterial
	err = tx.QueryRow(ctx, `
		INSERT INTO case_materials (case_id, material_id, quantity)
		VALUES ($1::uuid, $2::uuid, $3)
		ON CONFLICT (case_id, material_id) DO UPDATE SET quantity = case_materials.quantity + EXCLUDED.quantity
		RETURNING id::text, case_id::text, material_id::text,
			(SELECT name FROM materials WHERE id = $2::uuid),
			quantity
	`, caseID, materialID, quantity).Scan(&item.ID, &item.CaseID, &item.MaterialID, &item.MaterialName, &item.Quantity)
	if err != nil {
		return domain.CaseMaterial{}, fmt.Errorf("add case material: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.CaseMaterial{}, err
	}
	return item, nil
}

func (s *Store) RemoveCaseMaterial(ctx context.Context, caseID, lineID string) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM case_materials WHERE case_id = $1::uuid AND id = $2::uuid`, caseID, lineID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) CreateTag(ctx context.Context, name string) (domain.Tag, error) {
	var tag domain.Tag
	err := s.db.QueryRow(ctx, `
		INSERT INTO material_tags (name) VALUES ($1)
		ON CONFLICT (name) DO NOTHING
		RETURNING id::text, name, created_at`, name,
	).Scan(&tag.ID, &tag.Name, &tag.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Tag{}, domain.ErrAlreadyExists
	}
	if err != nil {
		return domain.Tag{}, fmt.Errorf("create tag: %w", err)
	}
	return tag, nil
}

func (s *Store) DeleteTag(ctx context.Context, id string) error {
	commandTag, err := s.db.Exec(ctx, `DELETE FROM material_tags WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if commandTag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) GetMaterialPicture(ctx context.Context, id string) ([]byte, string, error) {
	var data []byte
	var mime string
	err := s.db.QueryRow(ctx, `
		SELECT picture_data, picture_mime
		FROM materials
		WHERE id = $1`, id,
	).Scan(&data, &mime)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, "", domain.ErrNotFound
		}
		return nil, "", fmt.Errorf("get material picture: %w", err)
	}
	if len(data) == 0 || mime == "" {
		return nil, "", domain.ErrNotFound
	}
	return data, mime, nil
}

func (s *Store) SetMaterialPicture(ctx context.Context, id string, data []byte, mime string) error {
	commandTag, err := s.db.Exec(ctx, `
		UPDATE materials
		SET picture_data = $2, picture_mime = $3
		WHERE id = $1`, id, data, mime)
	if err != nil {
		return fmt.Errorf("set material picture: %w", err)
	}
	if commandTag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) DeleteMaterialPicture(ctx context.Context, id string) error {
	commandTag, err := s.db.Exec(ctx, `
		UPDATE materials
		SET picture_data = NULL, picture_mime = ''
		WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete material picture: %w", err)
	}
	if commandTag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ListEvents(ctx context.Context) ([]domain.Event, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id::text, name, COALESCE(customer_id::text, ''), customer_name, location,
		       starts_on::text, ends_on::text, status,
		       to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
		FROM events ORDER BY starts_on, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := make([]domain.Event, 0)
	for rows.Next() {
		var event domain.Event
		if err := rows.Scan(&event.ID, &event.Name, &event.CustomerID, &event.CustomerName, &event.Location, &event.StartsOn, &event.EndsOn, &event.Status, &event.CreatedAt); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (s *Store) CreateEvent(ctx context.Context, event domain.Event) (domain.Event, error) {
	err := s.db.QueryRow(ctx, `
		INSERT INTO events (name, customer_id, customer_name, location, starts_on, ends_on, status)
		VALUES ($1, NULLIF($2, '')::uuid, $3, $4, $5, $6, $7)
		RETURNING id::text, to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')`,
		event.Name, event.CustomerID, event.CustomerName, event.Location, event.StartsOn, event.EndsOn, event.Status,
	).Scan(&event.ID, &event.CreatedAt)
	if err != nil {
		return domain.Event{}, fmt.Errorf("create event: %w", err)
	}
	return event, nil
}

func (s *Store) DeleteEvent(ctx context.Context, id string) error {
	commandTag, err := s.db.Exec(ctx, `DELETE FROM events WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if commandTag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ListAvailability(ctx context.Context, eventID string) ([]domain.Material, error) {
	rows, err := s.db.Query(ctx, `
		SELECT m.id::text, m.sku, m.name, m.category, COALESCE(t.id::text, ''), COALESCE(t.name, ''),
		       m.total_quantity,
		       GREATEST(0, m.total_quantity - COALESCE(SUM(pl.quantity) FILTER (WHERE reserved.id IS NOT NULL), 0))::int AS available,
		       m.daily_rate_cents, (m.picture_data IS NOT NULL) AS has_picture, m.created_at
		FROM materials m
		LEFT JOIN material_tags t ON t.id = m.tag_id
		JOIN events target ON target.id = $1 AND target.status = 'confirmed'
		LEFT JOIN packing_list_lines pl ON pl.material_id = m.id
		LEFT JOIN events reserved ON reserved.id = pl.event_id
			AND reserved.status = 'confirmed'
			AND reserved.starts_on <= target.ends_on
			AND reserved.ends_on >= target.starts_on
		GROUP BY m.id, t.id, t.name
		ORDER BY m.name`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	materials := make([]domain.Material, 0)
	for rows.Next() {
		var item domain.Material
		if err := rows.Scan(&item.ID, &item.SKU, &item.Name, &item.Category, &item.TagID, &item.Tag, &item.TotalQuantity, &item.AvailableNow, &item.DailyRateCents, &item.HasPicture, &item.CreatedAt); err != nil {
			return nil, err
		}
		materials = append(materials, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	caseRows, err := s.db.Query(ctx, `
		SELECT cm.material_id::text, c.id::text, c.number, c.name, cm.quantity, c.created_at
		FROM case_materials cm
		JOIN cases c ON c.id = cm.case_id
		ORDER BY c.number
	`)
	if err != nil {
		return nil, err
	}
	defer caseRows.Close()
	casesByMaterial := make(map[string][]domain.Case)
	for caseRows.Next() {
		var materialID string
		var c domain.Case
		if err := caseRows.Scan(&materialID, &c.ID, &c.Number, &c.Name, &c.Quantity, &c.CreatedAt); err != nil {
			return nil, err
		}
		casesByMaterial[materialID] = append(casesByMaterial[materialID], c)
	}
	if err := caseRows.Err(); err != nil {
		return nil, err
	}
	for i := range materials {
		if list, ok := casesByMaterial[materials[i].ID]; ok {
			materials[i].Cases = list
		}
	}
	return materials, nil
}

func (s *Store) ListPackingLines(ctx context.Context, eventID string) ([]domain.PackingLine, error) {
	rows, err := s.db.Query(ctx, `
		SELECT pl.id::text, m.id::text, m.name, m.sku, COALESCE(t.name, ''), pl.quantity,
		       GREATEST(0, m.total_quantity - COALESCE((
		           SELECT SUM(other.quantity)
		           FROM packing_list_lines other
		           JOIN events other_event ON other_event.id = other.event_id
		           JOIN events current_event ON current_event.id = pl.event_id
		           WHERE other.material_id = m.id
		             AND other_event.status = 'confirmed'
		             AND other_event.starts_on <= current_event.ends_on
		             AND other_event.ends_on >= current_event.starts_on
		             AND other.event_id <> current_event.id
		       ), 0))::int AS available
		FROM packing_list_lines pl
		JOIN materials m ON m.id = pl.material_id
		LEFT JOIN material_tags t ON t.id = m.tag_id
		WHERE pl.event_id = $1
		ORDER BY m.name`, eventID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	defer rows.Close()
	lines := make([]domain.PackingLine, 0)
	for rows.Next() {
		var line domain.PackingLine
		if err := rows.Scan(&line.ID, &line.MaterialID, &line.MaterialName, &line.SKU, &line.Tag, &line.Quantity, &line.Available); err != nil {
			return nil, err
		}
		lines = append(lines, line)
	}
	return lines, rows.Err()
}

func (s *Store) AddPackingLine(ctx context.Context, eventID, materialID string, quantity int) (domain.PackingLine, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.PackingLine{}, err
	}
	defer tx.Rollback(ctx)

	var eventStart, eventEnd time.Time
	err = tx.QueryRow(ctx, `SELECT starts_on, ends_on FROM events WHERE id = $1 AND status = 'confirmed' FOR UPDATE`, eventID).Scan(&eventStart, &eventEnd)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.PackingLine{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.PackingLine{}, err
	}

	var total int
	var name, sku, materialTag string
	err = tx.QueryRow(ctx, `
		SELECT m.total_quantity, m.name, m.sku, COALESCE(t.name, '')
		FROM materials m
		LEFT JOIN material_tags t ON t.id = m.tag_id
		WHERE m.id = $1
		FOR UPDATE OF m`, materialID).Scan(&total, &name, &sku, &materialTag)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.PackingLine{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.PackingLine{}, err
	}
	var reserved int
	err = tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(pl.quantity), 0)::int
		FROM packing_list_lines pl
		JOIN events e ON e.id = pl.event_id
		WHERE pl.material_id = $1
		  AND e.status = 'confirmed' AND e.starts_on <= $3 AND e.ends_on >= $2`,
		materialID, eventStart, eventEnd).Scan(&reserved)
	if err != nil {
		return domain.PackingLine{}, err
	}
	if reserved > total || quantity > total-reserved {
		return domain.PackingLine{}, domain.ErrConflict
	}
	var line domain.PackingLine
	line.MaterialID = materialID
	line.MaterialName = name
	line.SKU = sku
	line.Tag = materialTag
	line.Quantity = quantity
	line.Available = total - reserved
	err = tx.QueryRow(ctx, `
		INSERT INTO packing_list_lines (event_id, material_id, quantity)
		VALUES ($1, $2, $3)
		ON CONFLICT (event_id, material_id)
		DO UPDATE SET quantity = packing_list_lines.quantity + EXCLUDED.quantity
		RETURNING id::text, quantity`,
		eventID, materialID, quantity).Scan(&line.ID, &line.Quantity)
	if err != nil {
		return domain.PackingLine{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.PackingLine{}, err
	}
	return line, nil
}

func (s *Store) RemovePackingLine(ctx context.Context, eventID, lineID string) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM packing_list_lines WHERE event_id = $1 AND id = $2`, eventID, lineID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ListDocuments(ctx context.Context) ([]domain.Document, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id::text, COALESCE(event_id::text, ''), number, kind, status, customer_name, currency, issue_date::text,
		       COALESCE(due_date::text, ''), net_cents, tax_cents, gross_cents, created_at
		FROM documents ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	documents := make([]domain.Document, 0)
	for rows.Next() {
		var doc domain.Document
		if err := rows.Scan(&doc.ID, &doc.EventID, &doc.Number, &doc.Kind, &doc.Status, &doc.CustomerName, &doc.Currency, &doc.IssueDate, &doc.DueDate, &doc.NetCents, &doc.TaxCents, &doc.GrossCents, &doc.CreatedAt); err != nil {
			return nil, err
		}
		documents = append(documents, doc)
	}
	return documents, rows.Err()
}

func (s *Store) GetDocument(ctx context.Context, id string) (domain.Document, error) {
	var doc domain.Document
	err := s.db.QueryRow(ctx, `
		SELECT id::text, COALESCE(event_id::text, ''), number, kind, status, customer_name, customer_email, street, postal_code,
		       city, country_code, currency, issue_date::text, COALESCE(due_date::text, ''),
		       net_cents, tax_cents, gross_cents, created_at
		FROM documents WHERE id = $1`, id).Scan(
		&doc.ID, &doc.EventID, &doc.Number, &doc.Kind, &doc.Status, &doc.CustomerName, &doc.CustomerEmail,
		&doc.Street, &doc.PostalCode, &doc.City, &doc.CountryCode, &doc.Currency,
		&doc.IssueDate, &doc.DueDate, &doc.NetCents, &doc.TaxCents, &doc.GrossCents, &doc.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Document{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Document{}, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT description, tag, quantity, unit_cents, tax_rate_bps, net_cents, tax_cents
		FROM document_lines WHERE document_id = $1 ORDER BY id`, id)
	if err != nil {
		return domain.Document{}, err
	}
	defer rows.Close()
	doc.Lines = make([]domain.DocumentLine, 0)
	for rows.Next() {
		var line domain.DocumentLine
		if err := rows.Scan(&line.Description, &line.Tag, &line.Quantity, &line.UnitCents, &line.TaxRateBPS, &line.NetCents, &line.TaxCents); err != nil {
			return domain.Document{}, err
		}
		doc.Lines = append(doc.Lines, line)
	}
	return doc, rows.Err()
}

func (s *Store) CreateDocument(ctx context.Context, input domain.DocumentInput) (domain.Document, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.Document{}, err
	}
	defer tx.Rollback(ctx)

	var sequence int64
	if err := tx.QueryRow(ctx, `SELECT nextval('document_number_seq')`).Scan(&sequence); err != nil {
		return domain.Document{}, err
	}
	prefix := "QUO"
	if input.Kind == "invoice" {
		prefix = "INV"
	}
	number := fmt.Sprintf("%s-%s-%06d", prefix, time.Now().Format("2006"), sequence)
	doc := domain.Document{
		Number: number, EventID: input.EventID, Kind: input.Kind, Status: "open", CustomerName: input.CustomerName,
		CustomerEmail: input.CustomerEmail, Street: input.Street, PostalCode: input.PostalCode,
		City: input.City, CountryCode: input.CountryCode, Currency: input.Currency,
		IssueDate: time.Now().Format("2006-01-02"), DueDate: input.DueDate,
		Lines: make([]domain.DocumentLine, 0, len(input.Lines)),
	}
	for _, inputLine := range input.Lines {
		net := int64(inputLine.Quantity) * inputLine.UnitCents
		tax := domain.CalculateTaxCents(net, inputLine.TaxRateBPS)
		doc.NetCents += net
		doc.TaxCents += tax
		doc.Lines = append(doc.Lines, domain.DocumentLine{
			Description: strings.TrimSpace(inputLine.Description), Tag: strings.TrimSpace(inputLine.Tag), Quantity: inputLine.Quantity,
			UnitCents: inputLine.UnitCents, TaxRateBPS: inputLine.TaxRateBPS, NetCents: net, TaxCents: tax,
		})
	}
	doc.GrossCents = doc.NetCents + doc.TaxCents
	err = tx.QueryRow(ctx, `
		INSERT INTO documents (number, kind, status, customer_name, customer_email, street, postal_code,
		                       city, country_code, currency, event_id, due_date, net_cents, tax_cents, gross_cents)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NULLIF($11, '')::uuid,
		        NULLIF($12, '')::date, $13, $14, $15)
		RETURNING id::text, issue_date::text, created_at`,
		doc.Number, doc.Kind, doc.Status, doc.CustomerName, doc.CustomerEmail, doc.Street, doc.PostalCode,
		doc.City, doc.CountryCode, doc.Currency, doc.EventID, doc.DueDate, doc.NetCents, doc.TaxCents, doc.GrossCents,
	).Scan(&doc.ID, &doc.IssueDate, &doc.CreatedAt)
	if err != nil {
		return domain.Document{}, err
	}
	for _, line := range doc.Lines {
		if _, err := tx.Exec(ctx, `
			INSERT INTO document_lines (document_id, description, tag, quantity, unit_cents, tax_rate_bps, net_cents, tax_cents)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			doc.ID, line.Description, line.Tag, line.Quantity, line.UnitCents, line.TaxRateBPS, line.NetCents, line.TaxCents); err != nil {
			return domain.Document{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Document{}, err
	}
	return doc, nil
}

func (s *Store) DeleteDocument(ctx context.Context, id string) error {
	commandTag, err := s.db.Exec(ctx, `DELETE FROM documents WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if commandTag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) Dashboard(ctx context.Context) (domain.Dashboard, error) {
	var dashboard domain.Dashboard
	err := s.db.QueryRow(ctx, `
		SELECT COUNT(*),
		       COALESCE(SUM(GREATEST(0, m.total_quantity - COALESCE((
		           SELECT SUM(pl.quantity) FROM packing_list_lines pl
		           JOIN events e ON e.id = pl.event_id
		           WHERE pl.material_id = m.id AND e.status = 'confirmed'
		             AND e.starts_on <= CURRENT_DATE AND e.ends_on >= CURRENT_DATE
		       ), 0))), 0)::int
		FROM materials m`).Scan(&dashboard.MaterialCount, &dashboard.AvailableUnits)
	if err != nil {
		return domain.Dashboard{}, err
	}
	err = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM events WHERE starts_on >= CURRENT_DATE AND status = 'confirmed'`).Scan(&dashboard.UpcomingEvents)
	if err != nil {
		return domain.Dashboard{}, err
	}
	err = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM documents WHERE kind = 'quote' AND status = 'open'`).Scan(&dashboard.OpenQuotes)
	if err != nil {
		return domain.Dashboard{}, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT id::text, name, customer_name, location, starts_on::text, ends_on::text, status,
		       to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
		FROM events WHERE starts_on >= CURRENT_DATE AND status = 'confirmed'
		ORDER BY starts_on LIMIT 5`)
	if err != nil {
		return domain.Dashboard{}, err
	}
	defer rows.Close()
	dashboard.RecentEvents = make([]domain.Event, 0)
	for rows.Next() {
		var event domain.Event
		if err := rows.Scan(&event.ID, &event.Name, &event.CustomerName, &event.Location, &event.StartsOn, &event.EndsOn, &event.Status, &event.CreatedAt); err != nil {
			return domain.Dashboard{}, err
		}
		dashboard.RecentEvents = append(dashboard.RecentEvents, event)
	}
	return dashboard, rows.Err()
}

func (s *Store) HasUsers(ctx context.Context) (bool, error) {
	var exists bool
	err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users)`).Scan(&exists)
	return exists, err
}

func (s *Store) CreateInitialAdmin(ctx context.Context, username, passwordHash string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(2026121301)`); err != nil {
		return err
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users)`).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return tx.Commit(ctx)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO users (username, password_hash, role) VALUES ($1, $2, 'admin')`, username, passwordHash); err != nil {
		return fmt.Errorf("create initial admin: %w", err)
	}
	return tx.Commit(ctx)
}

func (s *Store) GetAuthUserByUsername(ctx context.Context, username string) (domain.User, string, error) {
	var user domain.User
	var passwordHash string
	err := s.db.QueryRow(ctx, `
		SELECT id::text, username, role, password_change_required, totp_enabled, passkey_enabled, created_at, password_hash
		FROM users WHERE username = $1`, username,
	).Scan(&user.ID, &user.Username, &user.Role, &user.MustChangePassword, &user.TOTPEnabled, &user.PasskeyEnabled, &user.CreatedAt, &passwordHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, "", domain.ErrUnauthorized
	}
	return user, passwordHash, err
}

func (s *Store) GetAuthUserByID(ctx context.Context, id string) (domain.User, string, error) {
	var user domain.User
	var passwordHash string
	err := s.db.QueryRow(ctx, `
		SELECT id::text, username, role, password_change_required, totp_enabled, passkey_enabled, created_at, password_hash
		FROM users WHERE id = $1`, id,
	).Scan(&user.ID, &user.Username, &user.Role, &user.MustChangePassword, &user.TOTPEnabled, &user.PasskeyEnabled, &user.CreatedAt, &passwordHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, "", domain.ErrNotFound
	}
	return user, passwordHash, err
}

func (s *Store) ListUsers(ctx context.Context) ([]domain.User, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id::text, username, role, password_change_required, totp_enabled, passkey_enabled, created_at
		FROM users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := make([]domain.User, 0)
	for rows.Next() {
		var user domain.User
		if err := rows.Scan(&user.ID, &user.Username, &user.Role, &user.MustChangePassword, &user.TOTPEnabled, &user.PasskeyEnabled, &user.CreatedAt); err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return users, rows.Err()
}

func (s *Store) CreateUser(ctx context.Context, username, passwordHash string) (domain.User, error) {
	var user domain.User
	err := s.db.QueryRow(ctx, `
		INSERT INTO users (username, password_hash, role)
		VALUES ($1, $2, 'user')
		RETURNING id::text, username, role, password_change_required, totp_enabled, passkey_enabled, created_at`,
		username, passwordHash,
	).Scan(&user.ID, &user.Username, &user.Role, &user.MustChangePassword, &user.TOTPEnabled, &user.PasskeyEnabled, &user.CreatedAt)
	if err != nil {
		return domain.User{}, mapUserWriteError(err)
	}
	return user, nil
}

func (s *Store) UpdateUser(ctx context.Context, id, username, passwordHash string) (domain.User, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.User{}, err
	}
	defer tx.Rollback(ctx)

	var user domain.User
	if passwordHash == "" {
		err = tx.QueryRow(ctx, `
			UPDATE users SET username = $2, updated_at = now()
			WHERE id = $1 AND role = 'user'
			RETURNING id::text, username, role, password_change_required, totp_enabled, passkey_enabled, created_at`,
			id, username,
		).Scan(&user.ID, &user.Username, &user.Role, &user.MustChangePassword, &user.TOTPEnabled, &user.PasskeyEnabled, &user.CreatedAt)
	} else {
		err = tx.QueryRow(ctx, `
			UPDATE users SET username = $2, password_hash = $3, password_change_required = true,
			                 totp_secret_encrypted = NULL, totp_enabled = false, totp_last_step = 0,
			                 passkey_enabled = false, updated_at = now()
			WHERE id = $1 AND role = 'user'
			RETURNING id::text, username, role, password_change_required, totp_enabled, passkey_enabled, created_at`,
			id, username, passwordHash,
		).Scan(&user.ID, &user.Username, &user.Role, &user.MustChangePassword, &user.TOTPEnabled, &user.PasskeyEnabled, &user.CreatedAt)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.User{}, mapUserWriteError(err)
	}
	if passwordHash != "" {
		if _, err := tx.Exec(ctx, `DELETE FROM webauthn_credentials WHERE user_id = $1`, id); err != nil {
			return domain.User{}, err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM auth_sessions WHERE user_id = $1`, id); err != nil {
			return domain.User{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.User{}, err
	}
	return user, nil
}

func (s *Store) ResetInitialAdmin(ctx context.Context, username, passwordHash string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var userID string
	err = tx.QueryRow(ctx, `
		UPDATE users SET password_hash = $2, password_change_required = true,
		                 totp_secret_encrypted = NULL, totp_enabled = false, totp_last_step = 0,
		                 totp_failed_attempts = 0, totp_blocked_until = NULL,
		                 passkey_enabled = false, updated_at = now()
		WHERE username = $1 AND role = 'admin'
		RETURNING id::text`, username, passwordHash).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	if err != nil {
		return mapUserWriteError(err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM webauthn_credentials WHERE user_id = $1`, userID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM auth_sessions WHERE user_id = $1`, userID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) ChangePassword(ctx context.Context, userID, passwordHash, keepTokenHash string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	command, err := tx.Exec(ctx, `
		UPDATE users SET password_hash = $2, password_change_required = false, updated_at = now()
		WHERE id = $1`, userID, passwordHash)
	if err != nil {
		return mapUserWriteError(err)
	}
	if command.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM auth_sessions
		WHERE user_id = $1 AND token_hash <> $2`, userID, keepTokenHash); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) SetPendingTOTP(ctx context.Context, userID string, encryptedSecret []byte) error {
	command, err := s.db.Exec(ctx, `
		UPDATE users SET totp_secret_encrypted = $2, totp_last_step = 0, updated_at = now()
		WHERE id = $1 AND totp_enabled = false AND password_change_required = false`,
		userID, encryptedSecret,
	)
	if err != nil {
		return mapUserWriteError(err)
	}
	if command.RowsAffected() == 0 {
		return domain.ErrConflict
	}
	return nil
}

func (s *Store) GetTOTPSecret(ctx context.Context, userID string) ([]byte, error) {
	var encrypted []byte
	err := s.db.QueryRow(ctx, `
		SELECT totp_secret_encrypted FROM users WHERE id = $1 AND totp_secret_encrypted IS NOT NULL`,
		userID,
	).Scan(&encrypted)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	return encrypted, err
}

func (s *Store) TOTPAttemptAllowed(ctx context.Context, userID string) (bool, error) {
	var allowed bool
	err := s.db.QueryRow(ctx, `
		SELECT totp_blocked_until IS NULL OR totp_blocked_until <= now()
		FROM users WHERE id = $1`, userID).Scan(&allowed)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, domain.ErrNotFound
	}
	return allowed, err
}

func (s *Store) RecordTOTPFailure(ctx context.Context, userID string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var attempts int
	var blockedUntil *time.Time
	if err := tx.QueryRow(ctx, `
		SELECT totp_failed_attempts, totp_blocked_until
		FROM users WHERE id = $1 FOR UPDATE`, userID,
	).Scan(&attempts, &blockedUntil); errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	} else if err != nil {
		return err
	}
	now := time.Now()
	if blockedUntil != nil && !blockedUntil.After(now) {
		attempts = 0
	}
	attempts++
	var nextBlock any
	if attempts >= 10 {
		nextBlock = now.Add(15 * time.Minute)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE users SET totp_failed_attempts = $2, totp_blocked_until = $3
		WHERE id = $1`, userID, attempts, nextBlock); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) CompleteTOTPEnrollment(ctx context.Context, userID, tokenHash string, step int64) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	userResult, err := tx.Exec(ctx, `
		UPDATE users SET totp_enabled = true, totp_last_step = $2,
		                 totp_failed_attempts = 0, totp_blocked_until = NULL, updated_at = now()
		WHERE id = $1 AND totp_secret_encrypted IS NOT NULL AND totp_enabled = false AND totp_last_step < $2`,
		userID, step,
	)
	if err != nil {
		return err
	}
	if userResult.RowsAffected() == 0 {
		return domain.ErrConflict
	}
	sessionResult, err := tx.Exec(ctx, `
		UPDATE auth_sessions SET mfa_verified = true, mfa_verified_at = now()
		WHERE token_hash = $1 AND user_id = $2 AND expires_at > now()`,
		tokenHash, userID,
	)
	if err != nil {
		return err
	}
	if sessionResult.RowsAffected() == 0 {
		return domain.ErrUnauthorized
	}
	return tx.Commit(ctx)
}

func (s *Store) VerifyTOTPSession(ctx context.Context, userID, tokenHash string, step int64) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	userResult, err := tx.Exec(ctx, `
		UPDATE users SET totp_last_step = $2,
		                 totp_failed_attempts = 0, totp_blocked_until = NULL
		WHERE id = $1 AND totp_enabled = true AND totp_last_step < $2`,
		userID, step,
	)
	if err != nil {
		return err
	}
	if userResult.RowsAffected() == 0 {
		return domain.ErrUnauthorized
	}
	sessionResult, err := tx.Exec(ctx, `
		UPDATE auth_sessions SET mfa_verified = true, mfa_verified_at = now()
		WHERE token_hash = $1 AND user_id = $2 AND expires_at > now()`,
		tokenHash, userID,
	)
	if err != nil {
		return err
	}
	if sessionResult.RowsAffected() == 0 {
		return domain.ErrUnauthorized
	}
	return tx.Commit(ctx)
}

func (s *Store) ListWebAuthnCredentials(ctx context.Context, userID string) ([][]byte, error) {
	rows, err := s.db.Query(ctx, `
		SELECT credential_encrypted FROM webauthn_credentials
		WHERE user_id = $1 ORDER BY created_at`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	credentials := make([][]byte, 0)
	for rows.Next() {
		var encrypted []byte
		if err := rows.Scan(&encrypted); err != nil {
			return nil, err
		}
		credentials = append(credentials, encrypted)
	}
	return credentials, rows.Err()
}

func (s *Store) ListWebAuthnCredentialLabels(ctx context.Context, userID string) (map[string]string, error) {
	rows, err := s.db.Query(ctx, `
		SELECT credential_id, label FROM webauthn_credentials
		WHERE user_id = $1`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	labels := make(map[string]string)
	for rows.Next() {
		var credentialID []byte
		var label string
		if err := rows.Scan(&credentialID, &label); err != nil {
			return nil, err
		}
		labels[string(credentialID)] = label
	}
	return labels, rows.Err()
}

func (s *Store) RenameWebAuthnCredential(ctx context.Context, userID string, credentialID []byte, label string) error {
	result, err := s.db.Exec(ctx, `
		UPDATE webauthn_credentials SET label = $3
		WHERE user_id = $1 AND credential_id = $2`,
		userID, credentialID, label)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) SaveWebAuthnCeremony(ctx context.Context, tokenHash, userID, kind string, sessionData []byte, expiresAt time.Time) error {
	command, err := s.db.Exec(ctx, `
		INSERT INTO webauthn_ceremonies (session_token_hash, ceremony_type, user_id, session_data, expires_at)
		SELECT $1, $2, $3, $4::jsonb, $5
		WHERE EXISTS (
			SELECT 1 FROM auth_sessions
			WHERE token_hash = $1 AND user_id = $3 AND expires_at > now()
		)
		ON CONFLICT (session_token_hash, ceremony_type) DO UPDATE
		SET user_id = EXCLUDED.user_id, session_data = EXCLUDED.session_data, expires_at = EXCLUDED.expires_at`,
		tokenHash, kind, userID, string(sessionData), expiresAt)
	if err != nil {
		return err
	}
	if command.RowsAffected() == 0 {
		return domain.ErrUnauthorized
	}
	return nil
}

func (s *Store) ConsumeWebAuthnCeremony(ctx context.Context, tokenHash, kind string) (string, []byte, error) {
	var userID string
	var sessionData []byte
	err := s.db.QueryRow(ctx, `
		DELETE FROM webauthn_ceremonies
		WHERE session_token_hash = $1 AND ceremony_type = $2 AND expires_at > now()
		RETURNING user_id::text, session_data`, tokenHash, kind,
	).Scan(&userID, &sessionData)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, domain.ErrInvalidPasskey
	}
	return userID, sessionData, err
}

func (s *Store) CompleteWebAuthnRegistration(ctx context.Context, userID, tokenHash string, credentialID, encryptedCredential []byte) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `
		INSERT INTO webauthn_credentials (credential_id, user_id, credential_encrypted)
		SELECT $1, id, $3 FROM users
		WHERE id = $2 AND password_change_required = false`,
		credentialID, userID, encryptedCredential); err != nil {
		return mapUserWriteError(err)
	}
	userResult, err := tx.Exec(ctx, `
		UPDATE users SET passkey_enabled = true, updated_at = now() WHERE id = $1`,
		userID)
	if err != nil {
		return err
	}
	if userResult.RowsAffected() == 0 {
		return domain.ErrUnauthorized
	}
	sessionResult, err := tx.Exec(ctx, `
		UPDATE auth_sessions SET mfa_verified = true, mfa_verified_at = now()
		WHERE token_hash = $1 AND user_id = $2 AND expires_at > now()`,
		tokenHash, userID)
	if err != nil {
		return err
	}
	if sessionResult.RowsAffected() == 0 {
		return domain.ErrUnauthorized
	}
	return tx.Commit(ctx)
}

func (s *Store) CompleteWebAuthnLogin(ctx context.Context, userID, tokenHash string, credentialID, encryptedCredential []byte) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	credentialResult, err := tx.Exec(ctx, `
		UPDATE webauthn_credentials SET credential_encrypted = $3, last_used_at = now()
		WHERE user_id = $1 AND credential_id = $2`,
		userID, credentialID, encryptedCredential)
	if err != nil {
		return err
	}
	if credentialResult.RowsAffected() == 0 {
		return domain.ErrInvalidPasskey
	}
	sessionResult, err := tx.Exec(ctx, `
		UPDATE auth_sessions SET mfa_verified = true, mfa_verified_at = now()
		WHERE token_hash = $1 AND user_id = $2 AND expires_at > now()`,
		tokenHash, userID)
	if err != nil {
		return err
	}
	if sessionResult.RowsAffected() == 0 {
		return domain.ErrUnauthorized
	}
	return tx.Commit(ctx)
}

func (s *Store) DisableTOTP(ctx context.Context, userID, tokenHash string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var totpEnabled bool
	if err := tx.QueryRow(ctx, `SELECT totp_enabled FROM users WHERE id = $1 FOR UPDATE`, userID).Scan(&totpEnabled); errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	} else if err != nil {
		return err
	}
	if !totpEnabled {
		return domain.ErrNotFound
	}
	if err := lockVerifiedAuthSession(ctx, tx, userID, tokenHash); err != nil {
		return err
	}
	var passkeyCount int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM webauthn_credentials WHERE user_id = $1`, userID).Scan(&passkeyCount); err != nil {
		return err
	}
	if passkeyCount == 0 {
		return domain.ErrMFAFactorRequired
	}
	if _, err := tx.Exec(ctx, `
		UPDATE users SET totp_secret_encrypted = NULL, totp_enabled = false, totp_last_step = 0,
		                 totp_failed_attempts = 0, totp_blocked_until = NULL, updated_at = now()
		WHERE id = $1`, userID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM auth_sessions WHERE user_id = $1 AND token_hash <> $2`,
		userID, tokenHash); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) DeleteWebAuthnCredential(ctx context.Context, userID, tokenHash string, credentialID []byte) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var totpEnabled bool
	if err := tx.QueryRow(ctx, `SELECT totp_enabled FROM users WHERE id = $1 FOR UPDATE`, userID).Scan(&totpEnabled); errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	} else if err != nil {
		return err
	}
	if err := lockVerifiedAuthSession(ctx, tx, userID, tokenHash); err != nil {
		return err
	}
	var passkeyCount int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM webauthn_credentials WHERE user_id = $1`, userID).Scan(&passkeyCount); err != nil {
		return err
	}
	if !totpEnabled && passkeyCount <= 1 {
		return domain.ErrMFAFactorRequired
	}
	result, err := tx.Exec(ctx, `
		DELETE FROM webauthn_credentials WHERE user_id = $1 AND credential_id = $2`,
		userID, credentialID)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	if _, err := tx.Exec(ctx, `
		UPDATE users SET passkey_enabled = ($2 > 0), updated_at = now() WHERE id = $1`,
		userID, passkeyCount-1); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM auth_sessions WHERE user_id = $1 AND token_hash <> $2`,
		userID, tokenHash); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func lockVerifiedAuthSession(ctx context.Context, tx pgx.Tx, userID, tokenHash string) error {
	var verified, recent bool
	err := tx.QueryRow(ctx, `
		SELECT mfa_verified,
		       COALESCE(mfa_verified_at >= now() - ($3 * interval '1 second'), false)
		FROM auth_sessions
		WHERE token_hash = $1 AND user_id = $2 AND expires_at > now()
		FOR UPDATE`, tokenHash, userID, domain.MFAReauthenticationWindow.Seconds()).Scan(&verified, &recent)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !verified) {
		return domain.ErrUnauthorized
	}
	if err == nil && !recent {
		return domain.ErrMFAReauthenticationRequired
	}
	return err
}

func (s *Store) CreateSession(ctx context.Context, tokenHash, csrfHash, userID string, expiresAt time.Time) error {
	if _, err := s.db.Exec(ctx, `DELETE FROM auth_sessions WHERE expires_at <= now()`); err != nil {
		return err
	}
	_, err := s.db.Exec(ctx, `
		INSERT INTO auth_sessions (token_hash, csrf_hash, user_id, expires_at)
		VALUES ($1, $2, $3, $4)`, tokenHash, csrfHash, userID, expiresAt)
	return err
}

func (s *Store) GetSession(ctx context.Context, tokenHash string) (domain.User, string, error) {
	var user domain.User
	var csrfHash string
	err := s.db.QueryRow(ctx, `
		SELECT u.id::text, u.username, u.role, u.password_change_required, u.totp_enabled, u.passkey_enabled,
		       s.mfa_verified,
		       COALESCE(s.mfa_verified_at >= now() - ($1 * interval '1 second'), false),
		       u.created_at, s.csrf_hash
		FROM auth_sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $2 AND s.expires_at > now()`,
		domain.MFAReauthenticationWindow.Seconds(), tokenHash,
	).Scan(&user.ID, &user.Username, &user.Role, &user.MustChangePassword, &user.TOTPEnabled, &user.PasskeyEnabled,
		&user.MFAVerified, &user.MFAVerifiedRecently, &user.CreatedAt, &csrfHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, "", domain.ErrUnauthorized
	}
	return user, csrfHash, err
}

func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM auth_sessions WHERE token_hash = $1`, tokenHash)
	return err
}

func (s *Store) DeleteSessionsForUser(ctx context.Context, userID string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM auth_sessions WHERE user_id = $1`, userID)
	return err
}

func (s *Store) DeleteExpiredSessions(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `DELETE FROM auth_sessions WHERE expires_at <= now()`)
	return err
}

func mapUserWriteError(err error) error {
	var postgresError *pgconn.PgError
	if errors.As(err, &postgresError) {
		switch postgresError.Code {
		case "23505":
			return domain.ErrAlreadyExists
		case "22P02":
			return domain.ErrInvalidInput
		}
	}
	return err
}

func mapCustomerError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	var postgresError *pgconn.PgError
	if errors.As(err, &postgresError) {
		switch postgresError.Code {
		case "23505":
			return domain.ErrAlreadyExists
		case "22P02", "23502", "23514":
			return domain.ErrInvalidInput
		case "23503":
			return domain.ErrInUse
		}
	}
	return err
}

func (s *Store) ListCustomers(ctx context.Context, query string) ([]domain.Customer, error) {
	q := strings.TrimSpace(query)
	rows, err := s.db.Query(ctx, `
		SELECT
			c.id::text,
			c.name,
			c.contact_name,
			c.email,
			c.phone,
			c.street,
			c.postal_code,
			c.city,
			c.country,
			c.vat_id,
			c.notes,
			COUNT(e.id)::int AS event_count,
			to_char(c.created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
			to_char(c.updated_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
		FROM customers c
		LEFT JOIN events e ON e.customer_id = c.id
		WHERE ($1 = '' OR
			c.name ILIKE '%' || $1 || '%' OR
			c.contact_name ILIKE '%' || $1 || '%' OR
			c.email ILIKE '%' || $1 || '%' OR
			c.city ILIKE '%' || $1 || '%')
		GROUP BY c.id
		ORDER BY lower(c.name) ASC, c.created_at DESC
	`, q)
	if err != nil {
		return nil, mapCustomerError(err)
	}
	defer rows.Close()

	out := make([]domain.Customer, 0)
	for rows.Next() {
		var c domain.Customer
		if scanErr := rows.Scan(
			&c.ID, &c.Name, &c.ContactName, &c.Email, &c.Phone,
			&c.Street, &c.PostalCode, &c.City, &c.Country, &c.VatID, &c.Notes,
			&c.EventCount, &c.CreatedAt, &c.UpdatedAt,
		); scanErr != nil {
			return nil, mapCustomerError(scanErr)
		}
		out = append(out, c)
	}
	return out, mapCustomerError(rows.Err())
}

func (s *Store) GetCustomer(ctx context.Context, id string) (domain.Customer, error) {
	var c domain.Customer
	err := s.db.QueryRow(ctx, `
		SELECT
			c.id::text,
			c.name,
			c.contact_name,
			c.email,
			c.phone,
			c.street,
			c.postal_code,
			c.city,
			c.country,
			c.vat_id,
			c.notes,
			COUNT(e.id)::int AS event_count,
			to_char(c.created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
			to_char(c.updated_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
		FROM customers c
		LEFT JOIN events e ON e.customer_id = c.id
		WHERE c.id = $1::uuid
		GROUP BY c.id
	`, id).Scan(
		&c.ID, &c.Name, &c.ContactName, &c.Email, &c.Phone,
		&c.Street, &c.PostalCode, &c.City, &c.Country, &c.VatID, &c.Notes,
		&c.EventCount, &c.CreatedAt, &c.UpdatedAt,
	)
	if err != nil {
		return domain.Customer{}, mapCustomerError(err)
	}
	return c, nil
}

func (s *Store) CreateCustomer(ctx context.Context, input domain.CustomerInput) (domain.Customer, error) {
	var c domain.Customer
	err := s.db.QueryRow(ctx, `
		INSERT INTO customers (
			name, contact_name, email, phone, street, postal_code, city, country, vat_id, notes
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING
			id::text, name, contact_name, email, phone, street, postal_code, city, country, vat_id, notes,
			0::int,
			to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
			to_char(updated_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
	`,
		input.Name, input.ContactName, input.Email, input.Phone,
		input.Street, input.PostalCode, input.City, input.Country, input.VatID, input.Notes,
	).Scan(
		&c.ID, &c.Name, &c.ContactName, &c.Email, &c.Phone,
		&c.Street, &c.PostalCode, &c.City, &c.Country, &c.VatID, &c.Notes,
		&c.EventCount, &c.CreatedAt, &c.UpdatedAt,
	)
	if err != nil {
		return domain.Customer{}, mapCustomerError(err)
	}
	return c, nil
}

func (s *Store) UpdateCustomer(ctx context.Context, id string, input domain.CustomerInput) (domain.Customer, error) {
	var c domain.Customer
	err := s.db.QueryRow(ctx, `
		UPDATE customers
		SET
			name = $2,
			contact_name = $3,
			email = $4,
			phone = $5,
			street = $6,
			postal_code = $7,
			city = $8,
			country = $9,
			vat_id = $10,
			notes = $11,
			updated_at = now()
		WHERE id = $1::uuid
		RETURNING
			id::text, name, contact_name, email, phone, street, postal_code, city, country, vat_id, notes,
			(SELECT COUNT(*)::int FROM events WHERE customer_id = customers.id),
			to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
			to_char(updated_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
	`,
		id, input.Name, input.ContactName, input.Email, input.Phone,
		input.Street, input.PostalCode, input.City, input.Country, input.VatID, input.Notes,
	).Scan(
		&c.ID, &c.Name, &c.ContactName, &c.Email, &c.Phone,
		&c.Street, &c.PostalCode, &c.City, &c.Country, &c.VatID, &c.Notes,
		&c.EventCount, &c.CreatedAt, &c.UpdatedAt,
	)
	if err != nil {
		return domain.Customer{}, mapCustomerError(err)
	}
	return c, nil
}

func (s *Store) DeleteCustomer(ctx context.Context, id string) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM customers WHERE id = $1::uuid`, id)
	if err != nil {
		return mapCustomerError(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}
