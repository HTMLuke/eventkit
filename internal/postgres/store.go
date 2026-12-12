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
		       m.daily_rate_cents, m.created_at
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
		if err := rows.Scan(&item.ID, &item.SKU, &item.Name, &item.Category, &item.TagID, &item.Tag, &item.TotalQuantity, &item.AvailableNow, &item.DailyRateCents, &item.CreatedAt); err != nil {
			return nil, err
		}
		materials = append(materials, item)
	}
	return materials, rows.Err()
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

func (s *Store) ListEvents(ctx context.Context) ([]domain.Event, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id::text, name, customer_name, location, starts_on::text, ends_on::text, status, created_at
		FROM events ORDER BY starts_on, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := make([]domain.Event, 0)
	for rows.Next() {
		var event domain.Event
		if err := rows.Scan(&event.ID, &event.Name, &event.CustomerName, &event.Location, &event.StartsOn, &event.EndsOn, &event.Status, &event.CreatedAt); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (s *Store) CreateEvent(ctx context.Context, event domain.Event) (domain.Event, error) {
	err := s.db.QueryRow(ctx, `
		INSERT INTO events (name, customer_name, location, starts_on, ends_on, status)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id::text, created_at`,
		event.Name, event.CustomerName, event.Location, event.StartsOn, event.EndsOn, event.Status,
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
		       m.daily_rate_cents, m.created_at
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
		if err := rows.Scan(&item.ID, &item.SKU, &item.Name, &item.Category, &item.TagID, &item.Tag, &item.TotalQuantity, &item.AvailableNow, &item.DailyRateCents, &item.CreatedAt); err != nil {
			return nil, err
		}
		materials = append(materials, item)
	}
	return materials, rows.Err()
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
			Description: strings.TrimSpace(inputLine.Description), Quantity: inputLine.Quantity,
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
		SELECT id::text, name, customer_name, location, starts_on::text, ends_on::text, status, created_at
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
