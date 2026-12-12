# Eventkit

Eventkit is a locally runnable starter application for event equipment rental. The first release focuses on material availability, event packing lists, and quotes/invoices with a UBL 2.1 XML export.

## Architecture

- `cmd/server` wires configuration, logging, PostgreSQL, services, and HTTP.
- `internal/httpapi` contains separate Material, Event, Packing, Document, and Dashboard controllers.
- `internal/service` contains a separate service interface and implementation for each feature.
- `internal/repository` defines narrow, feature-specific repository interfaces; services depend only on the methods they need.
- `internal/postgres` implements that interface and owns embedded SQL migrations.
- `internal/domain` holds application models.
- `internal/webui` embeds the responsive frontend; the same Go server serves the UI and `/api`.

Add a feature by introducing its domain types, repository interface and PostgreSQL implementation, service interface/implementation, and controller. Register the controller in `NewRouter` and wire the service in `cmd/server`; existing feature controllers and services do not need to change. The frontend is plain HTML/CSS/JavaScript and has no separate build step.

## Run locally

Requirements: Go 1.27.5+ and Docker Compose.

1. Copy `.env.example` to `.env`, set a username and a unique password with at least 16 characters, and update the seller details before creating real invoices. You can generate a password with `openssl rand -hex 32`. Do not commit `.env`. For a terminal run, load the variables with `set -a && . ./.env && set +a`.
2. Start the complete container stack: `docker compose up --build -d`
3. Open [http://localhost:8080](http://localhost:8080); the browser will request your Basic Auth credentials.
4. Run checks with `go test ./...`

The Compose app connects to PostgreSQL over a private Docker network. PostgreSQL has no host-published port; its data is stored in the local `./data` directory, which is excluded from Git and the Docker build context. For native VS Code debugging with **Run Eventkit API**, use a PostgreSQL instance available at `localhost:5432` and set `DATABASE_URL` in `.env` accordingly. The Compose database is intentionally unreachable from host processes.

## Current functionality

- Inventory management with stock count, daily rate, and availability today.
- Material tags managed separately and reusable for material classification and invoice grouping.
- Events with date range, customer/organiser and venue; packing lists reserve materials across overlapping event dates. Requests that exceed stock are rejected.
- Quote and invoice records with customer/address details, line items and VAT rates.
- Create event-linked invoices from packing lists using each material's daily rate and the event duration.
- Downloadable UBL 2.1 XML for invoices and quotes.
- Downloadable PDF copies with invoice items grouped into tag sections.
- JSON request logs, health check at `/api/healthz`, graceful shutdown, PostgreSQL health checks and persistent database data under `./data`.

The XML export is a UBL 2.1 starting point, not a certified national e-invoice profile. Legal e-invoicing requirements vary by country and may require additional mandatory fields, identifiers, payment/tax data, validation and signing. Validate the generated XML against the target profile before production use. Configure the seller details in `.env`; the example values are for local development only.

HTTP Basic Auth protects the website, every API endpoint, and the health check. Basic Auth only encodes credentials; it does not encrypt them. For any network deployment, terminate HTTPS at a trusted reverse proxy or ingress, keep the app port private behind it, and inject the credentials from a secret manager. This is a shared login without per-user accounts or roles.

Removing an event also removes its packing-list lines but keeps linked documents and unlinks them. A material cannot be removed while it is used by a packing list. Removing a tag clears that tag from its materials, and removing a quote or invoice permanently removes its line items.

## API outline

- `GET|POST /api/materials`
- `DELETE /api/materials/{id}`
- `GET|POST /api/tags`
- `DELETE /api/tags/{id}`
- `GET|POST /api/events`
- `DELETE /api/events/{id}`
- `GET /api/events/{eventID}/availability`
- `GET|POST /api/events/{eventID}/packing-list`
- `DELETE /api/events/{eventID}/packing-list/{lineID}`
- `GET|POST /api/documents`
- `DELETE /api/documents/{id}`
- `GET /api/documents/{id}/pdf`
- `GET /api/documents/{id}/ubl.xml`
- `GET /api/dashboard`
