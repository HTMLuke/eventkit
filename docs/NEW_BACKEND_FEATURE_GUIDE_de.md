# Backend-Feature-Leitfaden (Eventkit)

Dieses Dokument beschreibt den standardisierten Ablauf, um ein neues Backend-Feature (inkl. Datenbank-Migration, Domain-Modell, Repository, Postgres-Store, Service, HTTP-Controller, Routing und Frontend-Anbindung) sauber und modular in **Eventkit** umzusetzen.

---

## 1. Architektur-Überblick (von unten nach oben)

1. **Database Migration (`internal/postgres/migrations/`)** – Tabellen, Indizes und Constraints anlegen (läuft beim Start automatisch über `store.migrate`).
2. **Domain (`internal/domain/models.go`)** – Datenstrukturen und fachliche Sentinel-Errors (`Err...`) definieren.
3. **Repository-Interface (`internal/repository/repository.go`)** – Schnittstelle für Datenzugriffe definieren und in `Store` einbetten.
4. **Postgres-Implementierung (`internal/postgres/store.go`)** – SQL-Abfragen, Transaktionen (`pgx.Tx`) und Fehler-Mappings (`domain.ErrNotFound`, `domain.ErrAlreadyExists`, `domain.ErrInvalidInput`, etc.) umsetzen.
5. **Service (`internal/service/<feature>_service.go`)** – Validierung, Trimmen/Normalisieren von Eingaben und Geschäftslogik kapseln.
6. **HTTP-Controller (`internal/httpapi/<feature>_controller.go`)** – HTTP-Routen registrieren, Request-Body dekodieren (`decodeBody`) und Antworten über `respond(...)` ausgeben.
7. **Verdrahtung (`main.go`)** – Service und Controller instanziieren und an `httpapi.NewRouter(...)` übergeben (`router.go` registriert alle `Controller` automatisch).
8. **Frontend (`webui/static/js/...`)** – State ergänzen, Daten in `loadCommon()` laden, Views rendern und `data-action`-Events im zentralen Click-Handler verdrahten.

---

## 2. Schritt-für-Schritt-Anleitung

### Schritt 1: SQL-Migration anlegen
* **Datei:** `internal/postgres/migrations/<NNN>_<feature>.sql` (fortlaufende Nummerierung, z. B. `014_sets.sql`).
* **Was rein gehört:**
  * `CREATE TABLE IF NOT EXISTS ...` mit UUIDs (`gen_random_uuid()`), `NOT NULL`, sinnvollen Defaults und `TIMESTAMPTZ NOT NULL DEFAULT now()`.
  * Fremdschlüssel (`REFERENCES ... ON DELETE CASCADE` oder `RESTRICT`, je nach Fachlichkeit).
  * `CHECK`-Constraints und partielle/eindeutige Indizes (`CREATE UNIQUE INDEX IF NOT EXISTS ...`) für Datenintegrität.

### Schritt 2: Domain-Modelle & Fehler prüfen/ergänzen
* **Datei:** `internal/domain/models.go`
* **Was rein gehört:**
  * `type <Feature> struct` mit klaren Go-Typen und `json:"..."`-Tags (ggf. `omitempty` bei optionalen Feldern).
  * Falls neue Fehlerfälle nötig sind: Sentinel-Errors in `var (...)` ergänzen, damit `httpapi.respond(...)` sie sauber auf HTTP-Statuscodes mappen kann.

### Schritt 3: Repository-Interface definieren
* **Datei:** `internal/repository/repository.go`
* **Was rein gehört:**
  * `type <Feature>Repository interface { ... }` mit `context.Context` als erstem Parameter jeder Methode.
  * `<Feature>Repository` in `type Store interface` einbetten, damit `*postgres.Store` das Interface erfüllt (`var _ repository.Store = (*Store)(nil)`).

### Schritt 4: Postgres-Store implementieren
* **Datei:** `internal/postgres/store.go`
* **Was rein gehört:**
  * Methoden auf `*Store` passend zu `<Feature>Repository`.
  * Immer `::text` bei UUIDs im `SELECT`/`RETURNING` casten, wenn das Domain-Struct `string` erwartet.
  * Leere Slices mit `make([]domain.<Type>, 0)` initialisieren, damit JSON `[]` statt `null` serialisiert.
  * Mehrschrittige Schreibvorgänge oder Prüfungen mit Abhängigkeiten in einer Transaktion (`s.db.Begin(ctx)` + `defer func() { _ = tx.Rollback(ctx) }()` + `tx.Commit(ctx)`) ausführen.
  * `pgx.ErrNoRows` und Postgres-Fehlercodes (`pgconn.PgError`) auf `domain.ErrNotFound`, `domain.ErrAlreadyExists`, `domain.ErrInvalidInput` usw. abbilden.

### Schritt 5: Service-Schicht anlegen
* **Datei:** `internal/service/<feature>_service.go`
* **Was rein gehört:**
  * Exportiertes Interface `type <Feature>Service interface { ... }` und private Implementierung `type <feature>Service struct { repository repository.<Feature>Repository }`.
  * Konstruktor `New<Feature>Service(repo repository.<Feature>Repository) <Feature>Service`.
  * Input-Validierung (`strings.TrimSpace`, Pflichtfelder, Längenlimits, Mengen/Zahlenbereiche) vor dem Repository-Aufruf – bei ungültigen Daten `domain.ErrInvalidInput` zurückgeben.

### Schritt 6: HTTP-Controller anlegen
* **Datei:** `internal/httpapi/<feature>_controller.go`
* **Was rein gehört:**
  * Struct `type <Feature>Controller struct { service service.<Feature>Service; logger *slog.Logger }` und `New<Feature>Controller(...)`.
  * `RegisterRoutes(mux *http.ServeMux)` mit Go-1.22+-Pattern-Syntax (`GET /api/...`, `POST /api/...`, `PUT /api/.../{id}`, `DELETE /api/.../{id}`).
  * Requests mit `decodeBody(w, r, &input)` einlesen (prüft Größenlimit, JSON-Syntax, unbekannte Felder und Einzel-JSON-Wert).
  * Responses über `respond(c.logger, w, result, err, http.StatusOK | http.StatusCreated)` senden; bei `DELETE` im Erfolgsfall `w.WriteHeader(http.StatusNoContent)` nutzen.

### Schritt 7: In `main.go` registrieren
* **Datei:** `main.go`
* **Was rein gehört:**
  * In `run(...)` innerhalb von `httpapi.NewRouter(...)` den neuen Controller mit seinem Service einhängen:
    ```go
    httpapi.New<Feature>Controller(service.New<Feature>Service(store), logger),
    ```
* **Hinweis zu `router.go`:** `NewRouter` iteriert automatisch über alle übergebenen `Controller` und ruft `RegisterRoutes(mux)` auf – dort sind in der Regel keine Änderungen nötig.

### Schritt 8: Frontend anbinden
* **Dateien:** `webui/static/js/modules/state.js`, `webui/static/js/modules/<feature>.js`, `webui/static/js/app.js`, `webui/index.html`
* **Was rein gehört:**
  * Initialen State (`<feature>: []`, `selected<Feature>: null`, Filter-/Suchfelder) in `state.js` anlegen.
  * Daten in `loadCommon()` via `api("/api/...")` laden.
  * `<script src="/js/modules/<feature>.js" defer></script>` in `webui/index.html` einbinden.
  * Titel/Untertitel in `titles` ergänzen, `renderPage()` und `headingButtons()` erweitern und alle `data-action`-Werte im zentralen Click-Handler in `app.js` verdrahten.

---

## 3. Checkliste vor dem Commit

- [ ] Migration ist idempotent (`IF NOT EXISTS`) und mit fortlaufender Nummer benannt.
- [ ] Alle Methoden aus `<Feature>Repository` sind auf `*postgres.Store` implementiert.
- [ ] Alle fachlichen Fehler werden als `domain.Err...` zurückgegeben (kein rohes SQL-/Treiber-Leak).
- [ ] `New<Feature>Controller(service.New<Feature>Service(store), logger)` ist in `main.go` eingetragen.
- [ ] `go test ./...` und `go build ./...` laufen fehlerfrei durch.