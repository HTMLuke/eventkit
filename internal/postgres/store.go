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

const adminRoleLockKey int64 = 2026121301

const eventMaterialRequirementsCTE = `
WITH raw_event_material_requirements AS (
	SELECT pl.event_id, pl.material_id, pl.quantity::bigint AS quantity
	FROM packing_list_lines pl
	UNION ALL
	SELECT ec.event_id, cm.material_id, (ec.quantity::bigint * cm.quantity::bigint)
	FROM event_cases ec
	JOIN case_materials cm ON cm.case_id = ec.case_id
	UNION ALL
	SELECT es.event_id, si.material_id, (es.quantity::bigint * si.quantity::bigint)
	FROM event_sets es
	JOIN set_items si ON si.set_id = es.set_id AND si.item_type = 'material'
	UNION ALL
	SELECT es.event_id, cm.material_id,
	       (es.quantity::bigint * si.quantity::bigint * cm.quantity::bigint)
	FROM event_sets es
	JOIN set_items si ON si.set_id = es.set_id AND si.item_type = 'case'
	JOIN case_materials cm ON cm.case_id = si.case_id
),
event_material_requirements AS (
	SELECT event_id, material_id, SUM(quantity)::bigint AS quantity
	FROM raw_event_material_requirements
	GROUP BY event_id, material_id
),
material_unit_counts AS (
	SELECT material_id, COUNT(*)::int AS total_quantity
	FROM material_units
	GROUP BY material_id
)
`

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
	rows, err := s.db.Query(ctx, eventMaterialRequirementsCTE+`
		SELECT m.id::text, m.sku, m.name, m.category, COALESCE(t.id::text, ''), COALESCE(t.name, ''),
		       COALESCE(mc.total_quantity, 0),
		       GREATEST(0, COALESCE(mc.total_quantity, 0) - COALESCE(SUM(req.quantity) FILTER (
		           WHERE e.starts_on <= CURRENT_DATE AND e.ends_on >= CURRENT_DATE
		             AND e.status = 'confirmed'
		       ), 0))::int AS available_now,
		       m.daily_rate_cents, m.weight_grams, (m.picture_data IS NOT NULL) AS has_picture, m.created_at
		FROM materials m
		LEFT JOIN tags t ON t.id = m.tag_id
		LEFT JOIN material_unit_counts mc ON mc.material_id = m.id
		LEFT JOIN event_material_requirements req ON req.material_id = m.id
		LEFT JOIN events e ON e.id = req.event_id
		GROUP BY m.id, t.id, t.name, mc.total_quantity
		ORDER BY m.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	materials := make([]domain.Material, 0)
	for rows.Next() {
		var item domain.Material
		if err := rows.Scan(&item.ID, &item.SKU, &item.Name, &item.Category, &item.TagID, &item.Tag, &item.TotalQuantity, &item.AvailableNow, &item.DailyRateCents, &item.WeightGrams, &item.HasPicture, &item.CreatedAt); err != nil {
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
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.Material{}, err
	}
	defer tx.Rollback(ctx)

	err = tx.QueryRow(ctx, `
		INSERT INTO materials (sku, name, category, tag_id, daily_rate_cents, weight_grams)
		VALUES ($1, $2, $3, NULLIF($4, '')::uuid, $5, $6)
		RETURNING id::text, created_at`,
		item.SKU, item.Name, item.Category, item.TagID, item.DailyRateCents, item.WeightGrams,
	).Scan(&item.ID, &item.CreatedAt)
	if err != nil {
		return domain.Material{}, fmt.Errorf("create material: %w", err)
	}
	if err := setMaterialUnitCount(ctx, tx, item.ID, item.TotalQuantity); err != nil {
		return domain.Material{}, fmt.Errorf("create material units: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Material{}, err
	}
	item.AvailableNow = item.TotalQuantity
	if item.TagID != "" {
		if err := s.db.QueryRow(ctx, `SELECT name FROM tags WHERE id = $1`, item.TagID).Scan(&item.Tag); err != nil {
			return domain.Material{}, fmt.Errorf("load material tag: %w", err)
		}
	}
	return item, nil
}

func (s *Store) UpdateMaterial(ctx context.Context, id string, item domain.Material) (domain.Material, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.Material{}, err
	}
	defer tx.Rollback(ctx)

	err = tx.QueryRow(ctx, `
		UPDATE materials
		SET sku = $2, name = $3, category = $4, tag_id = NULLIF($5, '')::uuid, daily_rate_cents = $6, weight_grams = $7
		WHERE id = $1
		RETURNING id::text, created_at, (picture_data IS NOT NULL)`,
		id, item.SKU, item.Name, item.Category, item.TagID, item.DailyRateCents, item.WeightGrams,
	).Scan(&item.ID, &item.CreatedAt, &item.HasPicture)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Material{}, domain.ErrNotFound
		}
		return domain.Material{}, fmt.Errorf("update material: %w", err)
	}
	if err := setMaterialUnitCount(ctx, tx, id, item.TotalQuantity); err != nil {
		return domain.Material{}, fmt.Errorf("update material units: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Material{}, err
	}
	item.AvailableNow = item.TotalQuantity
	if item.TagID != "" {
		if err := s.db.QueryRow(ctx, `SELECT name FROM tags WHERE id = $1`, item.TagID).Scan(&item.Tag); err != nil {
			return domain.Material{}, fmt.Errorf("load material tag: %w", err)
		}
	}
	return item, nil
}

func setMaterialUnitCount(ctx context.Context, tx pgx.Tx, materialID string, quantity int) error {
	var current int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*)::int FROM material_units WHERE material_id = $1::uuid`, materialID).Scan(&current); err != nil {
		return err
	}
	if quantity > current {
		_, err := tx.Exec(ctx, `
			INSERT INTO material_units (material_id)
			SELECT $1::uuid FROM generate_series(1, $2)`,
			materialID, quantity-current,
		)
		return err
	}
	if quantity < current {
		_, err := tx.Exec(ctx, `
			DELETE FROM material_units
			WHERE id IN (
				SELECT id FROM material_units
				WHERE material_id = $1::uuid
				ORDER BY created_at DESC, id DESC
				LIMIT $2
			)`,
			materialID, current-quantity,
		)
		return err
	}
	return nil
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
	rows, err := s.db.Query(ctx, `SELECT id::text, name, created_at FROM tags ORDER BY name`)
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
	rows, err := s.db.Query(ctx, `
		SELECT c.id::text, c.number, c.name, COALESCE(c.tag_id::text, ''), COALESCE(t.name, ''), c.created_at
		FROM cases c
		LEFT JOIN tags t ON t.id = c.tag_id
		ORDER BY c.created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cases := make([]domain.Case, 0)
	for rows.Next() {
		var c domain.Case
		if err := rows.Scan(&c.ID, &c.Number, &c.Name, &c.TagID, &c.Tag, &c.CreatedAt); err != nil {
			return nil, err
		}
		cases = append(cases, c)
	}
	return cases, rows.Err()
}

func (s *Store) CreateCase(ctx context.Context, number, name, tagID string) (domain.Case, error) {
	var c domain.Case
	err := s.db.QueryRow(ctx, `
		WITH inserted AS (
			INSERT INTO cases (number, name, tag_id)
			VALUES ($1, $2, NULLIF($3, '')::uuid)
			ON CONFLICT (number) DO NOTHING
			RETURNING id, number, name, tag_id, created_at
		)
		SELECT i.id::text, i.number, i.name, COALESCE(i.tag_id::text, ''), COALESCE(t.name, ''), i.created_at
		FROM inserted i
		LEFT JOIN tags t ON t.id = i.tag_id`,
		number, name, tagID,
	).Scan(&c.ID, &c.Number, &c.Name, &c.TagID, &c.Tag, &c.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Case{}, domain.ErrAlreadyExists
	}
	if err != nil {
		return domain.Case{}, fmt.Errorf("create case: %w", err)
	}
	return c, nil
}

func (s *Store) UpdateCase(ctx context.Context, id, name, tagID string) (domain.Case, error) {
	var c domain.Case
	err := s.db.QueryRow(ctx, `
		WITH updated AS (
			UPDATE cases
			SET name = $2, tag_id = NULLIF($3, '')::uuid
			WHERE id = $1::uuid
			RETURNING id, number, name, tag_id, created_at
		)
		SELECT u.id::text, u.number, u.name, COALESCE(u.tag_id::text, ''), COALESCE(t.name, ''), u.created_at
		FROM updated u
		LEFT JOIN tags t ON t.id = u.tag_id`,
		id, name, tagID,
	).Scan(&c.ID, &c.Number, &c.Name, &c.TagID, &c.Tag, &c.CreatedAt)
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

func (s *Store) AddCaseMaterial(ctx context.Context, caseID, materialID string, quantity int, transfers []domain.CaseTransferSource, resolution domain.ConflictResolution) (domain.CaseMaterial, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.CaseMaterial{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	transferTotal := 0
	transferByCase := make(map[string]int)
	for _, transfer := range transfers {
		if transfer.Quantity <= 0 || transfer.CaseID == "" || transfer.CaseID == caseID {
			continue
		}
		transferByCase[transfer.CaseID] += transfer.Quantity
		transferTotal += transfer.Quantity
	}
	caseIDs := []string{caseID}
	for sourceCaseID := range transferByCase {
		caseIDs = append(caseIDs, sourceCaseID)
	}
	sort.Strings(caseIDs)
	for _, lockCaseID := range caseIDs {
		var lockedCaseID string
		err := tx.QueryRow(ctx, `SELECT id::text FROM cases WHERE id = $1::uuid FOR UPDATE`, lockCaseID).Scan(&lockedCaseID)
		if errors.Is(err, pgx.ErrNoRows) {
			if lockCaseID == caseID {
				return domain.CaseMaterial{}, domain.ErrNotFound
			}
			return domain.CaseMaterial{}, fmt.Errorf("%w: source case not found", domain.ErrInvalidInput)
		}
		if err != nil {
			return domain.CaseMaterial{}, err
		}
	}

	var lockedMaterialID string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM materials WHERE id = $1::uuid FOR UPDATE`, materialID).Scan(&lockedMaterialID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.CaseMaterial{}, domain.ErrNotFound
		}
		return domain.CaseMaterial{}, fmt.Errorf("load material stock: %w", err)
	}
	var totalQuantity int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*)::int FROM material_units WHERE material_id = $1::uuid`, materialID).Scan(&totalQuantity); err != nil {
		return domain.CaseMaterial{}, fmt.Errorf("count material stock: %w", err)
	}

	var totalInCases int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(quantity), 0) FROM case_materials WHERE material_id = $1::uuid`, materialID).Scan(&totalInCases); err != nil {
		return domain.CaseMaterial{}, fmt.Errorf("sum case stock: %w", err)
	}
	unassigned := max(0, totalQuantity-totalInCases)

	for sourceCaseID, transferQuantity := range transferByCase {
		var sourceQuantity int
		err := tx.QueryRow(ctx, `SELECT quantity FROM case_materials WHERE case_id = $1::uuid AND material_id = $2::uuid FOR UPDATE`, sourceCaseID, materialID).Scan(&sourceQuantity)
		if errors.Is(err, pgx.ErrNoRows) || sourceQuantity < transferQuantity {
			return domain.CaseMaterial{}, fmt.Errorf("%w: source case does not have %d units", domain.ErrInvalidInput, transferQuantity)
		}
		if err != nil {
			return domain.CaseMaterial{}, fmt.Errorf("check source case: %w", err)
		}
	}

	if quantity > unassigned+transferTotal {
		return domain.CaseMaterial{}, fmt.Errorf("%w: only %d unassigned units available (need %d)", domain.ErrInvalidInput, unassigned, quantity)
	}

	deltas, err := s.caseMaterialDeltas(ctx, tx, caseID, materialID, quantity, transferByCase)
	if err != nil {
		return domain.CaseMaterial{}, err
	}
	if err := s.checkAndResolveMaterialDeltas(ctx, tx, deltas, resolution); err != nil {
		return domain.CaseMaterial{}, err
	}
	for sourceCaseID, transferQuantity := range transferByCase {
		var sourceQuantity int
		if err := tx.QueryRow(ctx, `SELECT quantity FROM case_materials WHERE case_id = $1::uuid AND material_id = $2::uuid`, sourceCaseID, materialID).Scan(&sourceQuantity); err != nil {
			return domain.CaseMaterial{}, err
		}
		if sourceQuantity == transferQuantity {
			if _, err := tx.Exec(ctx, `DELETE FROM case_materials WHERE case_id = $1::uuid AND material_id = $2::uuid`, sourceCaseID, materialID); err != nil {
				return domain.CaseMaterial{}, fmt.Errorf("delete source case material: %w", err)
			}
		} else {
			if _, err := tx.Exec(ctx, `UPDATE case_materials SET quantity = quantity - $3 WHERE case_id = $1::uuid AND material_id = $2::uuid`, sourceCaseID, materialID, transferQuantity); err != nil {
				return domain.CaseMaterial{}, fmt.Errorf("decrement source case material: %w", err)
			}
		}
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
		INSERT INTO tags (name) VALUES ($1)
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
	commandTag, err := s.db.Exec(ctx, `DELETE FROM tags WHERE id = $1`, id)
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
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.Event{}, err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `
		INSERT INTO events (name, customer_id, customer_name, location, starts_on, ends_on, status)
		VALUES ($1, NULLIF($2, '')::uuid, $3, $4, $5, $6, $7)
		RETURNING id::text, to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')`,
		event.Name, event.CustomerID, event.CustomerName, event.Location, event.StartsOn, event.EndsOn, event.Status,
	).Scan(&event.ID, &event.CreatedAt)
	if err != nil {
		return domain.Event{}, fmt.Errorf("create event: %w", err)
	}
	for _, day := range event.Schedule {
		if _, err := tx.Exec(ctx, `
			INSERT INTO event_schedule_days (event_id, day_date, start_time, end_time)
			VALUES ($1::uuid, $2::date, $3, $4)
			ON CONFLICT (event_id, day_date) DO UPDATE SET
				start_time = EXCLUDED.start_time,
				end_time = EXCLUDED.end_time
		`, event.ID, day.Date, day.StartTime, day.EndTime); err != nil {
			return domain.Event{}, fmt.Errorf("save event schedule day: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Event{}, err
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

func eventsTimeOverlapSQL(a, b string) string {
	return fmt.Sprintf(`EXISTS (
		SELECT 1
		FROM generate_series(
			GREATEST(%[1]s.starts_on, %[2]s.starts_on),
			LEAST(%[1]s.ends_on, %[2]s.ends_on),
			interval '1 day'
		) AS ov_d(day)
		LEFT JOIN event_schedule_days ov_a
			ON ov_a.event_id = %[1]s.id AND ov_a.day_date = ov_d.day::date
		LEFT JOIN event_schedule_days ov_b
			ON ov_b.event_id = %[2]s.id AND ov_b.day_date = ov_d.day::date
		WHERE COALESCE(ov_a.start_time, '00:00') < COALESCE(ov_b.end_time, '23:59')
		  AND COALESCE(ov_b.start_time, '00:00') < COALESCE(ov_a.end_time, '23:59')
	)`, a, b)
}

func (s *Store) ListAvailability(ctx context.Context, eventID string) ([]domain.Material, error) {
	rows, err := s.db.Query(ctx, eventMaterialRequirementsCTE+`
		SELECT m.id::text, m.sku, m.name, m.category, COALESCE(t.id::text, ''), COALESCE(t.name, ''),
		       COALESCE(mc.total_quantity, 0),
		       GREATEST(0, COALESCE(mc.total_quantity, 0) - COALESCE(SUM(req.quantity) FILTER (WHERE reserved.id IS NOT NULL), 0))::int AS available,
		       m.daily_rate_cents, m.weight_grams, (m.picture_data IS NOT NULL) AS has_picture, m.created_at
		FROM materials m
		LEFT JOIN tags t ON t.id = m.tag_id
		LEFT JOIN material_unit_counts mc ON mc.material_id = m.id
		JOIN events target ON target.id = $1 AND target.status = 'confirmed'
		LEFT JOIN event_material_requirements req ON req.material_id = m.id
		LEFT JOIN events reserved ON reserved.id = req.event_id
			AND reserved.status = 'confirmed'
			AND reserved.ends_on >= CURRENT_DATE
			AND reserved.starts_on <= target.ends_on
			AND reserved.ends_on >= target.starts_on
			AND `+eventsTimeOverlapSQL("reserved", "target")+`
		GROUP BY m.id, t.id, t.name, mc.total_quantity
		ORDER BY m.name`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	materials := make([]domain.Material, 0)
	for rows.Next() {
		var item domain.Material
		if err := rows.Scan(&item.ID, &item.SKU, &item.Name, &item.Category, &item.TagID, &item.Tag, &item.TotalQuantity, &item.AvailableNow, &item.DailyRateCents, &item.WeightGrams, &item.HasPicture, &item.CreatedAt); err != nil {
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
	rows, err := s.db.Query(ctx, eventMaterialRequirementsCTE+`
		SELECT COALESCE(pl.id::text, ''), m.id::text, m.name, m.sku, COALESCE(t.name, ''),
		       current.quantity::int,
		       COALESCE(pl.quantity, 0)::int AS direct_quantity,
		       GREATEST(0, COALESCE(mc.total_quantity, 0) - COALESCE((
		           SELECT SUM(other.quantity)
		           FROM event_material_requirements other
		           JOIN events other_event ON other_event.id = other.event_id
		           WHERE other.material_id = m.id
		             AND other_event.status = 'confirmed'
		             AND other_event.ends_on >= CURRENT_DATE
		             AND other_event.starts_on <= target.ends_on
		             AND other_event.ends_on >= target.starts_on
		             AND `+eventsTimeOverlapSQL("other_event", "target")+`
		       ), 0))::int AS available
		FROM events target
		JOIN event_material_requirements current ON current.event_id = target.id
		JOIN materials m ON m.id = current.material_id
		LEFT JOIN material_unit_counts mc ON mc.material_id = m.id
		LEFT JOIN tags t ON t.id = m.tag_id
		LEFT JOIN packing_list_lines pl ON pl.event_id = target.id AND pl.material_id = m.id
		WHERE target.id = $1 AND target.status = 'confirmed'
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
		if err := rows.Scan(&line.ID, &line.MaterialID, &line.MaterialName, &line.SKU, &line.Tag, &line.Quantity, &line.DirectQuantity, &line.Available); err != nil {
			return nil, err
		}
		lines = append(lines, line)
	}
	return lines, rows.Err()
}

func (s *Store) AddPackingLine(ctx context.Context, eventID, materialID string, quantity int, resolution domain.ConflictResolution) (domain.PackingLine, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.PackingLine{}, err
	}
	defer tx.Rollback(ctx)

	if err := s.checkAndResolveMaterialDeltas(ctx, tx, []materialDelta{{eventID: eventID, materialID: materialID, quantity: quantity}}, resolution); err != nil {
		return domain.PackingLine{}, err
	}
	stock, err := s.eventMaterialStock(ctx, tx, eventID, materialID)
	if err != nil {
		return domain.PackingLine{}, err
	}
	var line domain.PackingLine
	line.MaterialID = materialID
	line.MaterialName = stock.materialName
	line.SKU = stock.sku
	line.Tag = stock.tag
	line.Quantity = quantity
	line.Available = stock.available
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

type materialDelta struct {
	eventID    string
	materialID string
	quantity   int
}

type eventMaterialStock struct {
	eventName    string
	materialName string
	sku          string
	tag          string
	total        int
	available    int
}

func (s *Store) eventMaterialStock(ctx context.Context, tx pgx.Tx, eventID, materialID string) (eventMaterialStock, error) {
	var stock eventMaterialStock
	err := tx.QueryRow(ctx, eventMaterialRequirementsCTE+`
		SELECT e.name, m.name, m.sku, COALESCE(t.name, ''), COALESCE(mc.total_quantity, 0),
		       GREATEST(0, COALESCE(mc.total_quantity, 0) - COALESCE((
		           SELECT SUM(req.quantity)
		           FROM event_material_requirements req
		           JOIN events reserved ON reserved.id = req.event_id
		           WHERE req.material_id = m.id
		             AND reserved.status = 'confirmed'
		             AND reserved.ends_on >= CURRENT_DATE
		             AND reserved.starts_on <= e.ends_on
		             AND reserved.ends_on >= e.starts_on
		             AND `+eventsTimeOverlapSQL("reserved", "e")+`
		       ), 0))::int
		FROM events e
		JOIN materials m ON m.id = $2::uuid
		LEFT JOIN material_unit_counts mc ON mc.material_id = m.id
		LEFT JOIN tags t ON t.id = m.tag_id
		WHERE e.id = $1::uuid AND e.status = 'confirmed'`, eventID, materialID,
	).Scan(&stock.eventName, &stock.materialName, &stock.sku, &stock.tag, &stock.total, &stock.available)
	if errors.Is(err, pgx.ErrNoRows) {
		return eventMaterialStock{}, domain.ErrNotFound
	}
	if err != nil {
		return eventMaterialStock{}, fmt.Errorf("calculate event material availability: %w", err)
	}
	return stock, nil
}

func (s *Store) directBookingsForConflict(ctx context.Context, tx pgx.Tx, eventID, materialID string, lineIDs []string) ([]domain.DirectBooking, error) {
	query := `
		SELECT pl.id::text, e.id::text, e.name, pl.quantity
		FROM packing_list_lines pl
		JOIN events e ON e.id = pl.event_id
		JOIN events target ON target.id = $1::uuid
		WHERE pl.material_id = $2::uuid
		  AND e.id <> target.id
		  AND e.status = 'confirmed' AND e.ends_on >= CURRENT_DATE
		  AND e.starts_on <= target.ends_on AND e.ends_on >= target.starts_on
		  AND ` + eventsTimeOverlapSQL("e", "target")
	args := []any{eventID, materialID}
	if lineIDs != nil {
		query += ` AND pl.id::text = ANY($3::text[])`
		args = append(args, lineIDs)
	}
	query += ` ORDER BY e.starts_on, e.id, pl.id`
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	bookings := make([]domain.DirectBooking, 0)
	for rows.Next() {
		var booking domain.DirectBooking
		if err := rows.Scan(&booking.PackingLineID, &booking.EventID, &booking.EventName, &booking.Quantity); err != nil {
			return nil, err
		}
		bookings = append(bookings, booking)
	}
	return bookings, rows.Err()
}

func (s *Store) stockConflicts(ctx context.Context, tx pgx.Tx, deltas []materialDelta) ([]domain.StockConflict, error) {
	conflicts := make([]domain.StockConflict, 0)
	for _, delta := range deltas {
		if delta.quantity <= 0 {
			continue
		}
		stock, err := s.eventMaterialStock(ctx, tx, delta.eventID, delta.materialID)
		if err != nil {
			return nil, err
		}
		missing := stockShortfall(delta.quantity, stock.available)
		if missing == 0 {
			continue
		}
		bookings, err := s.directBookingsForConflict(ctx, tx, delta.eventID, delta.materialID, nil)
		if err != nil {
			return nil, err
		}
		conflicts = append(conflicts, domain.StockConflict{
			EventID: delta.eventID, EventName: stock.eventName,
			MaterialID: delta.materialID, MaterialName: stock.materialName,
			Needed: delta.quantity, Available: stock.available, Missing: missing,
			DirectIndividualBooking: len(bookings) != 0, DirectBookings: bookings,
		})
	}
	return conflicts, nil
}

func (s *Store) checkAndResolveMaterialDeltas(ctx context.Context, tx pgx.Tx, deltas []materialDelta, resolution domain.ConflictResolution) error {
	combined := make(map[string]materialDelta)
	for _, delta := range deltas {
		if delta.eventID == "" || delta.materialID == "" {
			return domain.ErrInvalidInput
		}
		key := delta.eventID + ":" + delta.materialID
		current := combined[key]
		current.eventID = delta.eventID
		current.materialID = delta.materialID
		current.quantity += delta.quantity
		combined[key] = current
	}
	deltas = deltas[:0]
	for _, delta := range combined {
		if delta.quantity > 0 {
			deltas = append(deltas, delta)
		}
	}
	sort.Slice(deltas, func(i, j int) bool {
		if deltas[i].eventID == deltas[j].eventID {
			return deltas[i].materialID < deltas[j].materialID
		}
		return deltas[i].eventID < deltas[j].eventID
	})
	if len(deltas) == 0 {
		return nil
	}

	materialIDs := make([]string, 0, len(deltas))
	seenMaterials := make(map[string]struct{}, len(deltas))
	for _, delta := range deltas {
		if _, ok := seenMaterials[delta.materialID]; !ok {
			seenMaterials[delta.materialID] = struct{}{}
			materialIDs = append(materialIDs, delta.materialID)
		}
	}
	sort.Strings(materialIDs)
	for _, materialID := range materialIDs {
		var lockedID string
		if err := tx.QueryRow(ctx, `SELECT id::text FROM materials WHERE id = $1::uuid FOR UPDATE`, materialID).Scan(&lockedID); errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		} else if err != nil {
			return fmt.Errorf("lock material stock: %w", err)
		}
	}

	conflicts, err := s.stockConflicts(ctx, tx, deltas)
	if err != nil || len(conflicts) == 0 {
		return err
	}
	if resolution.Resolve != "remove_from_events" || len(resolution.PackingLineIDs) == 0 {
		return &domain.StockConflictError{Conflicts: conflicts}
	}

	selected := make([]string, 0, len(resolution.PackingLineIDs))
	seenLines := make(map[string]struct{}, len(resolution.PackingLineIDs))
	for _, lineID := range resolution.PackingLineIDs {
		lineID = strings.TrimSpace(lineID)
		if lineID == "" {
			continue
		}
		if _, ok := seenLines[lineID]; !ok {
			seenLines[lineID] = struct{}{}
			selected = append(selected, lineID)
		}
	}
	if len(selected) == 0 {
		return &domain.StockConflictError{Conflicts: conflicts}
	}

	for _, delta := range deltas {
		stock, err := s.eventMaterialStock(ctx, tx, delta.eventID, delta.materialID)
		if err != nil {
			return err
		}
		missing := stockShortfall(delta.quantity, stock.available)
		if missing <= 0 {
			continue
		}
		bookings, err := s.directBookingsForConflict(ctx, tx, delta.eventID, delta.materialID, selected)
		if err != nil {
			return err
		}
		for _, booking := range bookings {
			if missing <= 0 {
				break
			}
			reduce := min(missing, booking.Quantity)
			if reduce == booking.Quantity {
				if _, err := tx.Exec(ctx, `DELETE FROM packing_list_lines WHERE id = $1::uuid`, booking.PackingLineID); err != nil {
					return fmt.Errorf("remove conflicting event booking: %w", err)
				}
			} else if _, err := tx.Exec(ctx, `UPDATE packing_list_lines SET quantity = quantity - $2 WHERE id = $1::uuid`, booking.PackingLineID, reduce); err != nil {
				return fmt.Errorf("reduce conflicting event booking: %w", err)
			}
			missing -= reduce
		}
		if missing > 0 {
			return &domain.StockConflictError{Conflicts: conflicts}
		}
	}

	conflicts, err = s.stockConflicts(ctx, tx, deltas)
	if err != nil {
		return err
	}
	if len(conflicts) != 0 {
		return &domain.StockConflictError{Conflicts: conflicts}
	}
	return nil
}

func stockShortfall(needed, available int) int {
	if needed <= available {
		return 0
	}
	return needed - available
}

func (s *Store) caseMaterialDeltas(ctx context.Context, tx pgx.Tx, caseID, materialID string, quantity int, transfers map[string]int) ([]materialDelta, error) {
	changes := map[string]int{caseID: quantity}
	for sourceCaseID, transferQuantity := range transfers {
		changes[sourceCaseID] -= transferQuantity
	}
	eventChanges := make(map[string]int)
	for changedCaseID, quantityDelta := range changes {
		rows, err := tx.Query(ctx, `
			SELECT ec.event_id::text, (ec.quantity::bigint * $2::bigint)::int
			FROM event_cases ec
			JOIN events e ON e.id = ec.event_id
			WHERE ec.case_id = $1::uuid AND e.status = 'confirmed' AND e.ends_on >= CURRENT_DATE
			UNION ALL
			SELECT es.event_id::text, (es.quantity::bigint * si.quantity::bigint * $2::bigint)::int
			FROM event_sets es
			JOIN set_items si ON si.set_id = es.set_id AND si.item_type = 'case' AND si.case_id = $1::uuid
			JOIN events e ON e.id = es.event_id
			WHERE e.status = 'confirmed' AND e.ends_on >= CURRENT_DATE
		`, changedCaseID, quantityDelta)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var eventID string
			var delta int
			if err := rows.Scan(&eventID, &delta); err != nil {
				rows.Close()
				return nil, err
			}
			eventChanges[eventID] += delta
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	deltas := make([]materialDelta, 0, len(eventChanges))
	for eventID, delta := range eventChanges {
		deltas = append(deltas, materialDelta{eventID: eventID, materialID: materialID, quantity: delta})
	}
	return deltas, nil
}

func (s *Store) setItemDeltas(ctx context.Context, tx pgx.Tx, setID, itemType, refID string, quantity int) ([]materialDelta, error) {
	query := `
		SELECT es.event_id::text, $2::uuid::text, (es.quantity::bigint * $3::bigint)::int
		FROM event_sets es
		JOIN events e ON e.id = es.event_id
		WHERE es.set_id = $1::uuid AND e.status = 'confirmed' AND e.ends_on >= CURRENT_DATE`
	if itemType == "case" {
		query = `
			SELECT es.event_id::text, cm.material_id::text,
			       (es.quantity::bigint * $3::bigint * cm.quantity::bigint)::int
			FROM event_sets es
			JOIN case_materials cm ON cm.case_id = $2::uuid
			JOIN events e ON e.id = es.event_id
			WHERE es.set_id = $1::uuid AND e.status = 'confirmed' AND e.ends_on >= CURRENT_DATE`
	}
	rows, err := tx.Query(ctx, query, setID, refID, quantity)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	deltas := make([]materialDelta, 0)
	for rows.Next() {
		var delta materialDelta
		if err := rows.Scan(&delta.eventID, &delta.materialID, &delta.quantity); err != nil {
			return nil, err
		}
		deltas = append(deltas, delta)
	}
	return deltas, rows.Err()
}

func (s *Store) eventSetMaterialDeltas(ctx context.Context, tx pgx.Tx, setID string, quantity int) ([]materialDelta, error) {
	rows, err := tx.Query(ctx, `
		SELECT material_id::text, SUM(quantity)::int
		FROM (
			SELECT si.material_id, (si.quantity::bigint * $2::bigint) AS quantity
			FROM set_items si
			WHERE si.set_id = $1::uuid AND si.item_type = 'material'
			UNION ALL
			SELECT cm.material_id, (si.quantity::bigint * cm.quantity::bigint * $2::bigint)
			FROM set_items si
			JOIN case_materials cm ON cm.case_id = si.case_id
			WHERE si.set_id = $1::uuid AND si.item_type = 'case'
		) required
		GROUP BY material_id`, setID, quantity)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	deltas := make([]materialDelta, 0)
	for rows.Next() {
		var materialID string
		var required int
		if err := rows.Scan(&materialID, &required); err != nil {
			return nil, err
		}
		deltas = append(deltas, materialDelta{materialID: materialID, quantity: required})
	}
	return deltas, rows.Err()
}

func (s *Store) eventCaseMaterialDeltas(ctx context.Context, tx pgx.Tx, caseID string, quantity int) ([]materialDelta, error) {
	rows, err := tx.Query(ctx, `
		SELECT material_id::text, SUM(quantity)::int
		FROM (
			SELECT cm.material_id, (cm.quantity::bigint * $2::bigint) AS quantity
			FROM case_materials cm
			WHERE cm.case_id = $1::uuid
		) required
		GROUP BY material_id`, caseID, quantity)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	deltas := make([]materialDelta, 0)
	for rows.Next() {
		var materialID string
		var required int
		if err := rows.Scan(&materialID, &required); err != nil {
			return nil, err
		}
		deltas = append(deltas, materialDelta{materialID: materialID, quantity: required})
	}
	return deltas, rows.Err()
}

func (s *Store) ListEventSets(ctx context.Context, eventID string) ([]domain.EventSetAssignment, error) {
	rows, err := s.db.Query(ctx, `
		SELECT es.id::text, es.event_id::text, es.set_id::text, st.name, es.quantity
		FROM event_sets es JOIN sets st ON st.id = es.set_id
		WHERE es.event_id = $1::uuid ORDER BY st.name`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	assignments := make([]domain.EventSetAssignment, 0)
	for rows.Next() {
		var assignment domain.EventSetAssignment
		if err := rows.Scan(&assignment.ID, &assignment.EventID, &assignment.SetID, &assignment.SetName, &assignment.Quantity); err != nil {
			return nil, err
		}
		assignments = append(assignments, assignment)
	}
	return assignments, rows.Err()
}

func (s *Store) AddEventSet(ctx context.Context, eventID, setID string, quantity int, resolution domain.ConflictResolution) (domain.EventSetAssignment, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.EventSetAssignment{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockConfirmedEvent(ctx, tx, eventID); err != nil {
		return domain.EventSetAssignment{}, err
	}
	var lockedSetID string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM sets WHERE id = $1::uuid FOR UPDATE`, setID).Scan(&lockedSetID); errors.Is(err, pgx.ErrNoRows) {
		return domain.EventSetAssignment{}, domain.ErrNotFound
	} else if err != nil {
		return domain.EventSetAssignment{}, err
	}
	caseRows, err := tx.Query(ctx, `
		SELECT c.id::text
		FROM set_items si JOIN cases c ON c.id = si.case_id
		WHERE si.set_id = $1::uuid AND si.item_type = 'case'
		ORDER BY c.id FOR UPDATE OF c`, setID)
	if err != nil {
		return domain.EventSetAssignment{}, err
	}
	for caseRows.Next() {
		var caseID string
		if err := caseRows.Scan(&caseID); err != nil {
			caseRows.Close()
			return domain.EventSetAssignment{}, err
		}
	}
	if err := caseRows.Err(); err != nil {
		caseRows.Close()
		return domain.EventSetAssignment{}, err
	}
	caseRows.Close()
	deltas, err := s.eventSetMaterialDeltas(ctx, tx, setID, quantity)
	if err != nil {
		return domain.EventSetAssignment{}, err
	}
	for i := range deltas {
		deltas[i].eventID = eventID
	}
	if err := s.checkAndResolveMaterialDeltas(ctx, tx, deltas, resolution); err != nil {
		return domain.EventSetAssignment{}, err
	}
	var assignment domain.EventSetAssignment
	err = tx.QueryRow(ctx, `
		INSERT INTO event_sets (event_id, set_id, quantity)
		VALUES ($1::uuid, $2::uuid, $3)
		ON CONFLICT (event_id, set_id)
		DO UPDATE SET quantity = event_sets.quantity + EXCLUDED.quantity
		RETURNING id::text, event_id::text, set_id::text, quantity`, eventID, setID, quantity,
	).Scan(&assignment.ID, &assignment.EventID, &assignment.SetID, &assignment.Quantity)
	if err != nil {
		return domain.EventSetAssignment{}, err
	}
	if err := tx.QueryRow(ctx, `SELECT name FROM sets WHERE id = $1::uuid`, setID).Scan(&assignment.SetName); err != nil {
		return domain.EventSetAssignment{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.EventSetAssignment{}, err
	}
	return assignment, nil
}

func (s *Store) RemoveEventSet(ctx context.Context, eventID, lineID string) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM event_sets WHERE event_id = $1::uuid AND id = $2::uuid`, eventID, lineID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ListEventCases(ctx context.Context, eventID string) ([]domain.EventCaseAssignment, error) {
	rows, err := s.db.Query(ctx, `
		SELECT ec.id::text, ec.event_id::text, ec.case_id::text, c.number, c.name, ec.quantity
		FROM event_cases ec JOIN cases c ON c.id = ec.case_id
		WHERE ec.event_id = $1::uuid ORDER BY c.number`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	assignments := make([]domain.EventCaseAssignment, 0)
	for rows.Next() {
		var assignment domain.EventCaseAssignment
		if err := rows.Scan(&assignment.ID, &assignment.EventID, &assignment.CaseID, &assignment.Number, &assignment.Name, &assignment.Quantity); err != nil {
			return nil, err
		}
		assignments = append(assignments, assignment)
	}
	return assignments, rows.Err()
}

func (s *Store) AddEventCase(ctx context.Context, eventID, caseID string, quantity int, resolution domain.ConflictResolution) (domain.EventCaseAssignment, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.EventCaseAssignment{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockConfirmedEvent(ctx, tx, eventID); err != nil {
		return domain.EventCaseAssignment{}, err
	}
	var lockedCaseID string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM cases WHERE id = $1::uuid FOR UPDATE`, caseID).Scan(&lockedCaseID); errors.Is(err, pgx.ErrNoRows) {
		return domain.EventCaseAssignment{}, domain.ErrNotFound
	} else if err != nil {
		return domain.EventCaseAssignment{}, err
	}
	deltas, err := s.eventCaseMaterialDeltas(ctx, tx, caseID, quantity)
	if err != nil {
		return domain.EventCaseAssignment{}, err
	}
	for i := range deltas {
		deltas[i].eventID = eventID
	}
	if err := s.checkAndResolveMaterialDeltas(ctx, tx, deltas, resolution); err != nil {
		return domain.EventCaseAssignment{}, err
	}
	var assignment domain.EventCaseAssignment
	err = tx.QueryRow(ctx, `
		INSERT INTO event_cases (event_id, case_id, quantity)
		VALUES ($1::uuid, $2::uuid, $3)
		ON CONFLICT (event_id, case_id)
		DO UPDATE SET quantity = event_cases.quantity + EXCLUDED.quantity
		RETURNING id::text, event_id::text, case_id::text, quantity`, eventID, caseID, quantity,
	).Scan(&assignment.ID, &assignment.EventID, &assignment.CaseID, &assignment.Quantity)
	if err != nil {
		return domain.EventCaseAssignment{}, err
	}
	if err := tx.QueryRow(ctx, `SELECT number, name FROM cases WHERE id = $1::uuid`, caseID).Scan(&assignment.Number, &assignment.Name); err != nil {
		return domain.EventCaseAssignment{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.EventCaseAssignment{}, err
	}
	return assignment, nil
}

func (s *Store) RemoveEventCase(ctx context.Context, eventID, lineID string) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM event_cases WHERE event_id = $1::uuid AND id = $2::uuid`, eventID, lineID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func lockConfirmedEvent(ctx context.Context, tx pgx.Tx, eventID string) error {
	var id string
	err := tx.QueryRow(ctx, `SELECT id::text FROM events WHERE id = $1::uuid AND status = 'confirmed' FOR UPDATE`, eventID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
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
		       COALESCE(SUM(GREATEST(0, (SELECT COUNT(*) FROM material_units WHERE material_id = m.id) - COALESCE((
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
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, adminRoleLockKey); err != nil {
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
		SELECT id::text, username, first_name, last_name, role, password_change_required, totp_enabled, passkey_enabled, created_at, password_hash
		FROM users WHERE username = $1`, username,
	).Scan(&user.ID, &user.Username, &user.FirstName, &user.LastName, &user.Role, &user.MustChangePassword, &user.TOTPEnabled, &user.PasskeyEnabled, &user.CreatedAt, &passwordHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, "", domain.ErrUnauthorized
	}
	return user, passwordHash, err
}

func (s *Store) GetAuthUserByID(ctx context.Context, id string) (domain.User, string, error) {
	var user domain.User
	var passwordHash string
	err := s.db.QueryRow(ctx, `
		SELECT id::text, username, first_name, last_name, role, password_change_required, totp_enabled, passkey_enabled, created_at, password_hash
		FROM users WHERE id = $1`, id,
	).Scan(&user.ID, &user.Username, &user.FirstName, &user.LastName, &user.Role, &user.MustChangePassword, &user.TOTPEnabled, &user.PasskeyEnabled, &user.CreatedAt, &passwordHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, "", domain.ErrNotFound
	}
	return user, passwordHash, err
}

func (s *Store) ListUsers(ctx context.Context) ([]domain.User, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id::text, username, first_name, last_name, role, password_change_required, totp_enabled, passkey_enabled, created_at
		FROM users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := make([]domain.User, 0)
	for rows.Next() {
		var user domain.User
		if err := rows.Scan(&user.ID, &user.Username, &user.FirstName, &user.LastName, &user.Role, &user.MustChangePassword, &user.TOTPEnabled, &user.PasskeyEnabled, &user.CreatedAt); err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return users, rows.Err()
}

func (s *Store) CreateUser(ctx context.Context, username, passwordHash, role, firstName, lastName string) (domain.User, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.User{}, err
	}
	defer tx.Rollback(ctx)
	if role == domain.RoleAdmin {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, adminRoleLockKey); err != nil {
			return domain.User{}, err
		}
	}
	var user domain.User
	err = tx.QueryRow(ctx, `
		INSERT INTO users (username, password_hash, role, first_name, last_name)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id::text, username, first_name, last_name, role, password_change_required, totp_enabled, passkey_enabled, created_at`,
		username, passwordHash, role, firstName, lastName,
	).Scan(&user.ID, &user.Username, &user.FirstName, &user.LastName, &user.Role, &user.MustChangePassword, &user.TOTPEnabled, &user.PasskeyEnabled, &user.CreatedAt)
	if err != nil {
		return domain.User{}, mapUserWriteError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.User{}, err
	}
	return user, nil
}

func (s *Store) UpdateUser(ctx context.Context, id, username, passwordHash, role, firstName, lastName string) (domain.User, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.User{}, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, adminRoleLockKey); err != nil {
		return domain.User{}, err
	}

	var user domain.User
	var previousRole string
	if err := tx.QueryRow(ctx, `SELECT role FROM users WHERE id = $1 FOR UPDATE`, id).Scan(&previousRole); errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, domain.ErrNotFound
	} else if err != nil {
		return domain.User{}, err
	}
	if previousRole == domain.RoleAdmin && role != domain.RoleAdmin {
		var adminCount int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM users WHERE role = 'admin'`).Scan(&adminCount); err != nil {
			return domain.User{}, err
		}
		if adminCount <= 1 {
			return domain.User{}, domain.ErrLastAdmin
		}
	}
	if passwordHash == "" {
		err = tx.QueryRow(ctx, `
			UPDATE users SET username = $2, role = $3, first_name = $4, last_name = $5, updated_at = now()
			WHERE id = $1
			RETURNING id::text, username, first_name, last_name, role, password_change_required, totp_enabled, passkey_enabled, created_at`,
			id, username, role, firstName, lastName,
		).Scan(&user.ID, &user.Username, &user.FirstName, &user.LastName, &user.Role, &user.MustChangePassword, &user.TOTPEnabled, &user.PasskeyEnabled, &user.CreatedAt)
	} else {
		err = tx.QueryRow(ctx, `
			UPDATE users SET username = $2, password_hash = $3, role = $4, first_name = $5, last_name = $6,
			                 password_change_required = true,
			                 totp_secret_encrypted = NULL, totp_enabled = false, totp_last_step = 0,
			                 passkey_enabled = false, updated_at = now()
			WHERE id = $1
			RETURNING id::text, username, first_name, last_name, role, password_change_required, totp_enabled, passkey_enabled, created_at`,
			id, username, passwordHash, role, firstName, lastName,
		).Scan(&user.ID, &user.Username, &user.FirstName, &user.LastName, &user.Role, &user.MustChangePassword, &user.TOTPEnabled, &user.PasskeyEnabled, &user.CreatedAt)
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
	}
	if passwordHash != "" || role != previousRole {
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
		SELECT u.id::text, u.username, u.first_name, u.last_name, u.role, u.password_change_required, u.totp_enabled, u.passkey_enabled,
		       s.mfa_verified,
		       COALESCE(s.mfa_verified_at >= now() - ($1 * interval '1 second'), false),
		       u.created_at, s.csrf_hash
		FROM auth_sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $2 AND s.expires_at > now()`,
		domain.MFAReauthenticationWindow.Seconds(), tokenHash,
	).Scan(&user.ID, &user.Username, &user.FirstName, &user.LastName, &user.Role, &user.MustChangePassword, &user.TOTPEnabled, &user.PasskeyEnabled,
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

func (s *Store) ListSets(ctx context.Context) ([]domain.Set, error) {
	rows, err := s.db.Query(ctx, `
		SELECT st.id::text, st.name, COUNT(si.id)::int AS item_count, st.created_at
		FROM sets st
		LEFT JOIN set_items si ON si.set_id = st.id
		GROUP BY st.id, st.name, st.created_at
		ORDER BY st.created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sets := make([]domain.Set, 0)
	for rows.Next() {
		var item domain.Set
		if err := rows.Scan(&item.ID, &item.Name, &item.ItemCount, &item.CreatedAt); err != nil {
			return nil, err
		}
		sets = append(sets, item)
	}
	return sets, rows.Err()
}

func (s *Store) CreateSet(ctx context.Context, name string) (domain.Set, error) {
	var item domain.Set
	err := s.db.QueryRow(ctx, `
		INSERT INTO sets (name) VALUES ($1)
		RETURNING id::text, name, 0 AS item_count, created_at`,
		name,
	).Scan(&item.ID, &item.Name, &item.ItemCount, &item.CreatedAt)
	if err != nil {
		return domain.Set{}, fmt.Errorf("create set: %w", err)
	}
	return item, nil
}

func (s *Store) UpdateSet(ctx context.Context, id, name string) (domain.Set, error) {
	var item domain.Set
	err := s.db.QueryRow(ctx, `
		UPDATE sets SET name = $2
		WHERE id = $1::uuid
		RETURNING id::text, name,
			(SELECT COUNT(*)::int FROM set_items WHERE set_id = sets.id),
			created_at`,
		id, name,
	).Scan(&item.ID, &item.Name, &item.ItemCount, &item.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Set{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Set{}, fmt.Errorf("update set: %w", err)
	}
	return item, nil
}

func (s *Store) DeleteSet(ctx context.Context, id string) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM sets WHERE id = $1::uuid`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ListSetItems(ctx context.Context, setID string) ([]domain.SetItem, error) {
	rows, err := s.db.Query(ctx, `
		SELECT si.id::text, si.set_id::text, si.item_type,
		       COALESCE(c.id::text, ''), COALESCE(c.number, ''), COALESCE(c.name, ''),
		       COALESCE(m.id::text, ''), COALESCE(m.name, ''),
		       si.quantity
		FROM set_items si
		LEFT JOIN cases c ON c.id = si.case_id
		LEFT JOIN materials m ON m.id = si.material_id
		WHERE si.set_id = $1::uuid
		ORDER BY si.created_at ASC`, setID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.SetItem, 0)
	for rows.Next() {
		var item domain.SetItem
		if err := rows.Scan(
			&item.ID, &item.SetID, &item.Type,
			&item.CaseID, &item.CaseNumber, &item.CaseName,
			&item.MaterialID, &item.MaterialName,
			&item.Quantity,
		); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) AddSetItem(ctx context.Context, setID, itemType, refID string, quantity int, resolution domain.ConflictResolution) (domain.SetItem, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.SetItem{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var lockedSetID string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM sets WHERE id = $1::uuid FOR UPDATE`, setID).Scan(&lockedSetID); errors.Is(err, pgx.ErrNoRows) {
		return domain.SetItem{}, domain.ErrNotFound
	} else if err != nil {
		return domain.SetItem{}, err
	}

	switch itemType {
	case "case":
		var caseID string
		if err := tx.QueryRow(ctx, `SELECT id::text FROM cases WHERE id = $1::uuid FOR UPDATE`, refID).Scan(&caseID); errors.Is(err, pgx.ErrNoRows) {
			return domain.SetItem{}, domain.ErrNotFound
		} else if err != nil {
			return domain.SetItem{}, err
		}
	case "material":
		var refExists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM materials WHERE id = $1::uuid)`, refID).Scan(&refExists); err != nil {
			return domain.SetItem{}, err
		}
		if !refExists {
			return domain.SetItem{}, domain.ErrNotFound
		}
	default:
		return domain.SetItem{}, domain.ErrInvalidInput
	}

	deltas, err := s.setItemDeltas(ctx, tx, setID, itemType, refID, quantity)
	if err != nil {
		return domain.SetItem{}, err
	}
	if err := s.checkAndResolveMaterialDeltas(ctx, tx, deltas, resolution); err != nil {
		return domain.SetItem{}, err
	}

	var item domain.SetItem
	switch itemType {
	case "case":
		var caseNumber, caseName string
		err := tx.QueryRow(ctx, `SELECT number, name FROM cases WHERE id = $1::uuid`, refID).Scan(&caseNumber, &caseName)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.SetItem{}, domain.ErrNotFound
		}
		if err != nil {
			return domain.SetItem{}, fmt.Errorf("load case: %w", err)
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO set_items (set_id, item_type, case_id, quantity)
			VALUES ($1::uuid, 'case', $2::uuid, $3)
			ON CONFLICT (set_id, case_id) WHERE item_type = 'case'
			DO UPDATE SET quantity = set_items.quantity + EXCLUDED.quantity
			RETURNING id::text, set_id::text, item_type, case_id::text, quantity`,
			setID, refID, quantity,
		).Scan(&item.ID, &item.SetID, &item.Type, &item.CaseID, &item.Quantity)
		if err != nil {
			return domain.SetItem{}, fmt.Errorf("add case to set: %w", err)
		}
		item.CaseNumber = caseNumber
		item.CaseName = caseName

	case "material":
		var materialName string
		err := tx.QueryRow(ctx, `SELECT name FROM materials WHERE id = $1::uuid`, refID).Scan(&materialName)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.SetItem{}, domain.ErrNotFound
		}
		if err != nil {
			return domain.SetItem{}, fmt.Errorf("load material: %w", err)
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO set_items (set_id, item_type, material_id, quantity)
			VALUES ($1::uuid, 'material', $2::uuid, $3)
			ON CONFLICT (set_id, material_id) WHERE item_type = 'material'
			DO UPDATE SET quantity = set_items.quantity + EXCLUDED.quantity
			RETURNING id::text, set_id::text, item_type, material_id::text, quantity`,
			setID, refID, quantity,
		).Scan(&item.ID, &item.SetID, &item.Type, &item.MaterialID, &item.Quantity)
		if err != nil {
			return domain.SetItem{}, fmt.Errorf("add material to set: %w", err)
		}
		item.MaterialName = materialName

	default:
		return domain.SetItem{}, domain.ErrInvalidInput
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.SetItem{}, err
	}
	return item, nil
}

func (s *Store) RemoveSetItem(ctx context.Context, setID, lineID string) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM set_items WHERE set_id = $1::uuid AND id = $2::uuid`, setID, lineID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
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

func (s *Store) GetWorkspaceSettings(ctx context.Context) (domain.WorkspaceSettings, error) {
	var out domain.WorkspaceSettings
	err := s.db.QueryRow(ctx, `
		SELECT
			org_name, org_street, org_postal_code, org_city, org_country_code, org_vat_id, org_email, org_phone,
			billing_profile, billing_default_currency, billing_language, billing_date_format, default_staff_hourly_rate_cents, billing_iban, billing_bic,
			billing_endpoint_id, billing_endpoint_scheme, billing_zero_tax_category, billing_tax_exemption_reason,
			quote_intro_de, quote_outro_de, quote_intro_en, quote_outro_en,
			invoice_intro_de, invoice_outro_de, invoice_intro_en, invoice_outro_en
		FROM workspace_settings
		WHERE id = 1
	`).Scan(
		&out.Organization.Name,
		&out.Organization.Street,
		&out.Organization.PostalCode,
		&out.Organization.City,
		&out.Organization.CountryCode,
		&out.Organization.VATID,
		&out.Organization.Email,
		&out.Organization.Phone,
		&out.Billing.Profile,
		&out.Billing.DefaultCurrency,
		&out.Billing.Language,
		&out.Billing.DateFormat,
		&out.Billing.DefaultStaffHourlyRateCents,
		&out.Billing.IBAN,
		&out.Billing.BIC,
		&out.Billing.EndpointID,
		&out.Billing.EndpointScheme,
		&out.Billing.ZeroTaxCategory,
		&out.Billing.TaxExemptionReason,
		&out.Billing.QuoteIntroDE,
		&out.Billing.QuoteOutroDE,
		&out.Billing.QuoteIntroEN,
		&out.Billing.QuoteOutroEN,
		&out.Billing.InvoiceIntroDE,
		&out.Billing.InvoiceOutroDE,
		&out.Billing.InvoiceIntroEN,
		&out.Billing.InvoiceOutroEN,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.WorkspaceSettings{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.WorkspaceSettings{}, err
	}
	return out, nil
}

func (s *Store) SaveWorkspaceSettings(ctx context.Context, settings domain.WorkspaceSettings) (domain.WorkspaceSettings, error) {
	var out domain.WorkspaceSettings
	err := s.db.QueryRow(ctx, `
		INSERT INTO workspace_settings (
			id,
			org_name, org_street, org_postal_code, org_city, org_country_code, org_vat_id, org_email, org_phone,
			billing_profile, billing_default_currency, billing_language, billing_date_format, default_staff_hourly_rate_cents, billing_iban, billing_bic,
			billing_endpoint_id, billing_endpoint_scheme, billing_zero_tax_category, billing_tax_exemption_reason,
			quote_intro_de, quote_outro_de, quote_intro_en, quote_outro_en,
			invoice_intro_de, invoice_outro_de, invoice_intro_en, invoice_outro_en,
			updated_at
		) VALUES (
			1,
			$1, $2, $3, $4, $5, $6, $7, $8,
			$9, $10, $11, $12, $13, $14, $15,
			$16, $17, $18, $19,
			$20, $21, $22, $23,
			$24, $25, $26, $27,
			now()
		)
		ON CONFLICT (id) DO UPDATE SET
			org_name = EXCLUDED.org_name,
			org_street = EXCLUDED.org_street,
			org_postal_code = EXCLUDED.org_postal_code,
			org_city = EXCLUDED.org_city,
			org_country_code = EXCLUDED.org_country_code,
			org_vat_id = EXCLUDED.org_vat_id,
			org_email = EXCLUDED.org_email,
			org_phone = EXCLUDED.org_phone,
			billing_profile = EXCLUDED.billing_profile,
			billing_default_currency = EXCLUDED.billing_default_currency,
			billing_language = EXCLUDED.billing_language,
			billing_date_format = EXCLUDED.billing_date_format,
			default_staff_hourly_rate_cents = EXCLUDED.default_staff_hourly_rate_cents,
			billing_iban = EXCLUDED.billing_iban,
			billing_bic = EXCLUDED.billing_bic,
			billing_endpoint_id = EXCLUDED.billing_endpoint_id,
			billing_endpoint_scheme = EXCLUDED.billing_endpoint_scheme,
			billing_zero_tax_category = EXCLUDED.billing_zero_tax_category,
			billing_tax_exemption_reason = EXCLUDED.billing_tax_exemption_reason,
			quote_intro_de = EXCLUDED.quote_intro_de,
			quote_outro_de = EXCLUDED.quote_outro_de,
			quote_intro_en = EXCLUDED.quote_intro_en,
			quote_outro_en = EXCLUDED.quote_outro_en,
			invoice_intro_de = EXCLUDED.invoice_intro_de,
			invoice_outro_de = EXCLUDED.invoice_outro_de,
			invoice_intro_en = EXCLUDED.invoice_intro_en,
			invoice_outro_en = EXCLUDED.invoice_outro_en,
			updated_at = now()
		RETURNING
			org_name, org_street, org_postal_code, org_city, org_country_code, org_vat_id, org_email, org_phone,
			billing_profile, billing_default_currency, billing_language, billing_date_format, default_staff_hourly_rate_cents, billing_iban, billing_bic,
			billing_endpoint_id, billing_endpoint_scheme, billing_zero_tax_category, billing_tax_exemption_reason,
			quote_intro_de, quote_outro_de, quote_intro_en, quote_outro_en,
			invoice_intro_de, invoice_outro_de, invoice_intro_en, invoice_outro_en
	`,
		settings.Organization.Name,
		settings.Organization.Street,
		settings.Organization.PostalCode,
		settings.Organization.City,
		settings.Organization.CountryCode,
		settings.Organization.VATID,
		settings.Organization.Email,
		settings.Organization.Phone,
		settings.Billing.Profile,
		settings.Billing.DefaultCurrency,
		settings.Billing.Language,
		settings.Billing.DateFormat,
		settings.Billing.DefaultStaffHourlyRateCents,
		settings.Billing.IBAN,
		settings.Billing.BIC,
		settings.Billing.EndpointID,
		settings.Billing.EndpointScheme,
		settings.Billing.ZeroTaxCategory,
		settings.Billing.TaxExemptionReason,
		settings.Billing.QuoteIntroDE,
		settings.Billing.QuoteOutroDE,
		settings.Billing.QuoteIntroEN,
		settings.Billing.QuoteOutroEN,
		settings.Billing.InvoiceIntroDE,
		settings.Billing.InvoiceOutroDE,
		settings.Billing.InvoiceIntroEN,
		settings.Billing.InvoiceOutroEN,
	).Scan(
		&out.Organization.Name,
		&out.Organization.Street,
		&out.Organization.PostalCode,
		&out.Organization.City,
		&out.Organization.CountryCode,
		&out.Organization.VATID,
		&out.Organization.Email,
		&out.Organization.Phone,
		&out.Billing.Profile,
		&out.Billing.DefaultCurrency,
		&out.Billing.Language,
		&out.Billing.DateFormat,
		&out.Billing.DefaultStaffHourlyRateCents,
		&out.Billing.IBAN,
		&out.Billing.BIC,
		&out.Billing.EndpointID,
		&out.Billing.EndpointScheme,
		&out.Billing.ZeroTaxCategory,
		&out.Billing.TaxExemptionReason,
		&out.Billing.QuoteIntroDE,
		&out.Billing.QuoteOutroDE,
		&out.Billing.QuoteIntroEN,
		&out.Billing.QuoteOutroEN,
		&out.Billing.InvoiceIntroDE,
		&out.Billing.InvoiceOutroDE,
		&out.Billing.InvoiceIntroEN,
		&out.Billing.InvoiceOutroEN,
	)
	if err != nil {
		return domain.WorkspaceSettings{}, err
	}
	return out, nil
}

func (s *Store) ListStaff(ctx context.Context) ([]domain.StaffMember, error) {
	rows, err := s.db.Query(ctx, `
		SELECT
			st.id::text,
			COALESCE(st.user_id::text, ''),
			COALESCE(u.username, ''),
			st.first_name,
			st.last_name,
			st.role,
			st.email,
			st.phone,
			st.notes,
			st.hourly_rate_cents,
			st.created_at,
			st.updated_at
		FROM staff st
		LEFT JOIN users u ON u.id = st.user_id
		ORDER BY LOWER(st.last_name), LOWER(st.first_name), st.created_at
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.StaffMember, 0)
	for rows.Next() {
		var m domain.StaffMember
		if err := rows.Scan(
			&m.ID, &m.UserID, &m.Username, &m.FirstName, &m.LastName,
			&m.Role, &m.Email, &m.Phone, &m.Notes, &m.HourlyRateCents, &m.CreatedAt, &m.UpdatedAt,
		); err != nil {
			return nil, err
		}
		items = append(items, m)
	}
	return items, rows.Err()
}

func (s *Store) CreateStaff(ctx context.Context, input domain.StaffMember) (domain.StaffMember, error) {
	var m domain.StaffMember
	err := s.db.QueryRow(ctx, `
		INSERT INTO staff (user_id, first_name, last_name, role, email, phone, notes, hourly_rate_cents)
		VALUES (NULLIF($1, '')::uuid, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id::text, COALESCE(user_id::text, ''), first_name, last_name, role, email, phone, notes, hourly_rate_cents, created_at, updated_at
	`,
		input.UserID, input.FirstName, input.LastName, input.Role, input.Email, input.Phone, input.Notes, input.HourlyRateCents,
	).Scan(
		&m.ID, &m.UserID, &m.FirstName, &m.LastName,
		&m.Role, &m.Email, &m.Phone, &m.Notes, &m.HourlyRateCents, &m.CreatedAt, &m.UpdatedAt,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			if pgErr.Code == "23505" {
				return domain.StaffMember{}, domain.ErrAlreadyExists
			}
			if pgErr.Code == "22P02" || pgErr.Code == "23503" {
				return domain.StaffMember{}, domain.ErrInvalidInput
			}
		}
		return domain.StaffMember{}, err
	}
	return m, nil
}

func (s *Store) UpdateStaff(ctx context.Context, id string, input domain.StaffMember) (domain.StaffMember, error) {
	var m domain.StaffMember
	err := s.db.QueryRow(ctx, `
		UPDATE staff
		SET
			user_id = NULLIF($2, '')::uuid,
			first_name = $3,
			last_name = $4,
			role = $5,
			email = $6,
			phone = $7,
			notes = $8,
			hourly_rate_cents = $9,
			updated_at = now()
		WHERE id = $1::uuid
		RETURNING id::text, COALESCE(user_id::text, ''), first_name, last_name, role, email, phone, notes, hourly_rate_cents, created_at, updated_at
	`,
		id, input.UserID, input.FirstName, input.LastName, input.Role, input.Email, input.Phone, input.Notes, input.HourlyRateCents,
	).Scan(
		&m.ID, &m.UserID, &m.FirstName, &m.LastName,
		&m.Role, &m.Email, &m.Phone, &m.Notes, &m.HourlyRateCents, &m.CreatedAt, &m.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StaffMember{}, domain.ErrNotFound
	}
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			if pgErr.Code == "23505" {
				return domain.StaffMember{}, domain.ErrAlreadyExists
			}
			if pgErr.Code == "22P02" || pgErr.Code == "23503" {
				return domain.StaffMember{}, domain.ErrInvalidInput
			}
		}
		return domain.StaffMember{}, err
	}
	return m, nil
}

func (s *Store) DeleteStaff(ctx context.Context, id string) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM staff WHERE id = $1::uuid`, id)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "22P02" {
			return domain.ErrInvalidInput
		}
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ListEventStaff(ctx context.Context, eventID string) ([]domain.EventStaffAssignment, error) {
	rows, err := s.db.Query(ctx, `
		SELECT
			es.id::text,
			es.event_id::text,
			es.staff_id::text,
			st.first_name,
			st.last_name,
			COALESCE(u.username, ''),
			st.role,
			st.hourly_rate_cents
		FROM event_staff es
		JOIN staff st ON st.id = es.staff_id
		LEFT JOIN users u ON u.id = st.user_id
		WHERE es.event_id = $1::uuid
		ORDER BY LOWER(st.last_name), LOWER(st.first_name), es.created_at
	`, eventID)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "22P02" {
			return nil, domain.ErrInvalidInput
		}
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.EventStaffAssignment, 0)
	for rows.Next() {
		var a domain.EventStaffAssignment
		if err := rows.Scan(
			&a.ID, &a.EventID, &a.StaffID, &a.FirstName, &a.LastName,
			&a.Username, &a.Role, &a.HourlyRateCents,
		); err != nil {
			return nil, err
		}
		items = append(items, a)
	}
	return items, rows.Err()
}

func (s *Store) AddEventStaff(ctx context.Context, eventID, staffID string) (domain.EventStaffAssignment, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.EventStaffAssignment{}, err
	}
	defer tx.Rollback(ctx)

	var conflictExists bool
	err = tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM events target
			JOIN event_staff es ON es.staff_id = $2::uuid AND es.event_id <> target.id
			JOIN events other ON other.id = es.event_id AND other.status = 'confirmed'
			WHERE target.id = $1::uuid
			  AND other.starts_on <= target.ends_on
			  AND other.ends_on >= target.starts_on
			  AND EXISTS (
				SELECT 1
				FROM generate_series(
					GREATEST(target.starts_on, other.starts_on),
					LEAST(target.ends_on, other.ends_on),
					interval '1 day'
				) AS d(day)
				LEFT JOIN event_schedule_days ts
					ON ts.event_id = target.id AND ts.day_date = d.day::date
				LEFT JOIN event_schedule_days os
					ON os.event_id = other.id AND os.day_date = d.day::date
				WHERE COALESCE(ts.start_time, '00:00') < COALESCE(os.end_time, '23:59')
				  AND COALESCE(os.start_time, '00:00') < COALESCE(ts.end_time, '23:59')
			  )
		)
	`, eventID, staffID).Scan(&conflictExists)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && (pgErr.Code == "22P02" || pgErr.Code == "23503") {
			return domain.EventStaffAssignment{}, domain.ErrInvalidInput
		}
		return domain.EventStaffAssignment{}, err
	}
	if conflictExists {
		return domain.EventStaffAssignment{}, domain.ErrAlreadyExists
	}

	var a domain.EventStaffAssignment
	err = tx.QueryRow(ctx, `
		INSERT INTO event_staff (event_id, staff_id)
		VALUES ($1::uuid, $2::uuid)
		ON CONFLICT (event_id, staff_id) DO UPDATE SET staff_id = EXCLUDED.staff_id
		RETURNING id::text, event_id::text, staff_id::text
	`, eventID, staffID).Scan(&a.ID, &a.EventID, &a.StaffID)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && (pgErr.Code == "22P02" || pgErr.Code == "23503") {
			return domain.EventStaffAssignment{}, domain.ErrInvalidInput
		}
		return domain.EventStaffAssignment{}, err
	}
	_ = tx.QueryRow(ctx, `
		SELECT st.first_name, st.last_name, COALESCE(u.username, ''), st.role, st.hourly_rate_cents
		FROM staff st
		LEFT JOIN users u ON u.id = st.user_id
		WHERE st.id = $1::uuid
	`, staffID).Scan(&a.FirstName, &a.LastName, &a.Username, &a.Role, &a.HourlyRateCents)
	if err := tx.Commit(ctx); err != nil {
		return domain.EventStaffAssignment{}, err
	}
	return a, nil
}

func (s *Store) RemoveEventStaff(ctx context.Context, eventID, staffID string) error {
	tag, err := s.db.Exec(ctx, `
		DELETE FROM event_staff WHERE event_id = $1::uuid AND staff_id = $2::uuid
	`, eventID, staffID)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "22P02" {
			return domain.ErrInvalidInput
		}
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ListStaffAvailability(ctx context.Context, eventID string) ([]domain.StaffAvailability, error) {
	rows, err := s.db.Query(ctx, `
		SELECT
			st.id::text,
			st.first_name,
			st.last_name,
			COALESCE(u.username, ''),
			st.role,
			st.hourly_rate_cents,
			COALESCE(conflict.name, '') AS conflict_event_name
		FROM staff st
		LEFT JOIN users u ON u.id = st.user_id
		LEFT JOIN LATERAL (
			SELECT other.name
			FROM events target
			JOIN event_staff es ON es.staff_id = st.id AND es.event_id <> target.id
			JOIN events other ON other.id = es.event_id AND other.status = 'confirmed'
			WHERE target.id = $1::uuid
			  AND other.starts_on <= target.ends_on
			  AND other.ends_on >= target.starts_on
			  AND EXISTS (
				SELECT 1
				FROM generate_series(
					GREATEST(target.starts_on, other.starts_on),
					LEAST(target.ends_on, other.ends_on),
					interval '1 day'
				) AS d(day)
				LEFT JOIN event_schedule_days ts
					ON ts.event_id = target.id AND ts.day_date = d.day::date
				LEFT JOIN event_schedule_days os
					ON os.event_id = other.id AND os.day_date = d.day::date
				WHERE COALESCE(ts.start_time, '00:00') < COALESCE(os.end_time, '23:59')
				  AND COALESCE(os.start_time, '00:00') < COALESCE(ts.end_time, '23:59')
			  )
			LIMIT 1
		) conflict ON true
		ORDER BY LOWER(st.last_name), LOWER(st.first_name), st.created_at
	`, eventID)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "22P02" {
			return nil, domain.ErrInvalidInput
		}
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.StaffAvailability, 0)
	for rows.Next() {
		var a domain.StaffAvailability
		if err := rows.Scan(
			&a.ID, &a.FirstName, &a.LastName, &a.Username,
			&a.Role, &a.HourlyRateCents, &a.ConflictEventName,
		); err != nil {
			return nil, err
		}
		a.Available = a.ConflictEventName == ""
		items = append(items, a)
	}
	return items, rows.Err()
}

func (s *Store) CreateMaterialsBulk(ctx context.Context, items []domain.Material) ([]domain.Material, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	created := make([]domain.Material, 0, len(items))
	for _, item := range items {
		err := tx.QueryRow(ctx, `
			INSERT INTO materials (sku, name, category, tag_id, daily_rate_cents, weight_grams)
			VALUES ($1, $2, $3, NULLIF($4, '')::uuid, $5, $6)
			RETURNING id::text, created_at`,
			item.SKU, item.Name, item.Category, item.TagID, item.DailyRateCents, item.WeightGrams,
		).Scan(&item.ID, &item.CreatedAt)
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return nil, domain.ErrAlreadyExists
			}
			return nil, fmt.Errorf("create material %q: %w", item.SKU, err)
		}
		if err := setMaterialUnitCount(ctx, tx, item.ID, item.TotalQuantity); err != nil {
			return nil, fmt.Errorf("create units for material %q: %w", item.SKU, err)
		}
		item.AvailableNow = item.TotalQuantity
		created = append(created, item)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return created, nil
}

func (s *Store) CreateTagsBulk(ctx context.Context, names []string) ([]domain.Tag, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	tags := make([]domain.Tag, 0, len(names))
	for _, name := range names {
		var t domain.Tag
		err := tx.QueryRow(ctx, `
			INSERT INTO tags (name)
			VALUES ($1)
			ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name
			RETURNING id::text, name, created_at
		`, name).Scan(&t.ID, &t.Name, &t.CreatedAt)
		if err != nil {
			return nil, fmt.Errorf("create tag %q: %w", name, err)
		}
		tags = append(tags, t)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return tags, nil
}
