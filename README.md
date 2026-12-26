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

1. Copy `.env.example` to `.env`. Set `POSTGRES_PASSWORD`, a 64-character hex `AUTH_ENCRYPTION_KEY`, and `INITIAL_ADMIN_USERNAME` plus a unique `INITIAL_ADMIN_PASSWORD` of at least 10 characters. Generate secrets with `openssl rand -hex 32`. Keep the database password consistent with the password configured inside an existing `./data` database; changing the environment variable alone does not rotate a database password. Do not commit `.env`. Back up `AUTH_ENCRYPTION_KEY` securely: it is required to decrypt stored TOTP secrets and encrypted passkey credentials. The initial administrator is created only when the database has no users; after creation, these environment variables do not change the account. For a terminal run, load the variables with `set -a && . ./.env && set +a`.
2. Press F5 in VS Code using **Run Eventkit API**. The pre-launch task starts the PostgreSQL container, and Go connects to it through `127.0.0.1:5432`.
3. Open [http://localhost:8080](http://localhost:8080) and sign in with the initial administrator credentials.
4. To run the full app in containers instead, use `docker compose up --build -d` and open [http://localhost:8079](http://localhost:8079).
5. Run checks with `go test ./...`

PostgreSQL's host port is published only on `127.0.0.1`, not on any network interface, so VS Code's host Go process can connect while the database remains inaccessible from the internet. The app container also connects directly over its private Docker network. Database data is stored in `./data`, excluded from Git and the Docker build context. Leave `DATABASE_URL` blank to build the host connection URL from `POSTGRES_PASSWORD`; set it explicitly only when using a different database.

## Current functionality

- Inventory management with stock count, daily rate, and availability today.
- Material tags managed separately and reusable for material classification and invoice grouping.
- Cases store material quantities, and Sets dynamically bundle cases and individual materials.
- Events with date range, customer/organiser and venue; packing lists can reserve materials directly or through Cases and Sets. Requirements are flattened dynamically across overlapping event dates. Stock conflicts return affected events and can be resolved by reducing explicitly selected individual event bookings.
- Quote and invoice records with customer/address details, line items and VAT rates.
- Create event-linked invoices from packing lists using each material's daily rate and the event duration.
- Downloadable UBL 2.1 XML for invoices and quotes.
- Downloadable PDF copies with invoice items grouped into tag sections.
- JSON request logs, health check at `/api/healthz`, graceful shutdown, PostgreSQL health checks and persistent database data under `./data`.
- Persistent user accounts with `admin` and `user` roles. Both roles can use all event and inventory features; only admins can manage accounts and workspace settings. Admins can assign either role when creating or editing accounts. At least one administrator must remain, and role changes revoke the affected user's active sessions.

Passwords are stored as Argon2id hashes and must be at least 10 characters. Every account must change its initial password and enroll either TOTP or a FIDO2/WebAuthn passkey before accessing the workspace. The password is still required at every login; a passkey is an alternative to TOTP only as the second factor. Login attempts are limited by source address and username, with IPv6 addresses grouped by `/64`; password changes use the MFA attempt throttle and share a four-slot password-hashing limit with login. TOTP codes are single-use, and TOTP secrets and passkey credentials are encrypted in PostgreSQL with AES-GCM using `AUTH_ENCRYPTION_KEY`. WebAuthn ceremonies are short-lived, single-use, and bound to the current authenticated session. Set `WEBAUTHN_RP_ID` to the site hostname and `WEBAUTHN_RP_ORIGINS` to a comma-separated list of exact allowed origins; the localhost defaults support VS Code on port 8080 and Compose on port 8079. Production must use the HTTPS origin and matching RP ID. Browser passkeys require a secure context; browsers permit localhost for local development. From **Account security**, users can add or remove passkeys, name each passkey after registration, and disable TOTP. At least one second factor must remain configured; factor changes require a fresh MFA verification within five minutes, and other active sessions are revoked when factors are removed. Users may use either TOTP or a passkey when both are configured. Browser sessions use random, database-backed tokens in HttpOnly, SameSite=Strict cookies; state-changing API requests require a CSRF token. Sessions expire after 12 hours, and changing a user's password revokes their active sessions and clears that user's registered passkeys and TOTP setup. Role changes revoke the affected user's active sessions. Usernames are case-insensitive. The first admin credentials are used only to bootstrap an empty database. The user-management screen lists all accounts, their current role, and their password/MFA setup status.

Passkey registration leaves authenticator attachment unrestricted, so the browser can offer platform authenticators such as Windows Hello, iCloud Keychain and Android's passkey provider, or a roaming FIDO2 key such as a YubiKey. Passkeys require discoverable credentials and user verification; a YubiKey must support both (typically with its FIDO2 PIN configured). On Linux, Chrome can offer Google Password Manager, which backs up and syncs passkeys with the Google Account; compatible browsers can also use FIDO2 security keys. This is not the same as Windows Hello's device-bound, local-only storage. Phones accessing a remote Eventkit server need its HTTPS origin and a matching `WEBAUTHN_RP_ID`; the localhost defaults work only when the browser is on the server device.

For a network deployment, use HTTPS at a trusted reverse proxy or ingress, keep the app port private, and set `AUTH_COOKIE_SECURE=true`; do not expose the app over plaintext HTTP. The default Compose port binding is loopback-only for local use. Use a secret manager for initial admin credentials and remove them from the deployment environment after bootstrapping. On a test deployment, `docker compose exec app /app/eventkit reset-initial-admin` resets the configured initial admin to `INITIAL_ADMIN_PASSWORD`, requires a password change at next login, clears TOTP and passkeys, and revokes that user's sessions. The reset targets the admin whose current username matches `INITIAL_ADMIN_USERNAME`, so update that setting if the bootstrap admin is renamed. This destructive command requires `INITIAL_ADMIN_USERNAME` and `INITIAL_ADMIN_PASSWORD` in the app environment; do not retain or use those bootstrap credentials as a production reset mechanism.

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
- `GET|POST /api/events/{eventID}/sets`, `DELETE /api/events/{eventID}/sets/{lineID}`
- `GET|POST /api/events/{eventID}/cases`, `DELETE /api/events/{eventID}/cases/{lineID}`
- `GET|POST /api/cases`, `PUT|DELETE /api/cases/{id}`, `GET|POST /api/cases/{id}/materials`
- `DELETE /api/cases/{id}/materials/{lineID}`
- `GET|POST /api/sets`, `PUT|DELETE /api/sets/{id}`, `GET|POST /api/sets/{id}/items`
- `DELETE /api/sets/{id}/items/{lineID}`
- `GET|POST /api/documents`
- `DELETE /api/documents/{id}`
- `GET /api/documents/{id}/pdf`
- `GET /api/documents/{id}/ubl.xml`
- `GET /api/dashboard`
- `POST /api/auth/login`, `GET /api/auth/me`, `POST /api/auth/logout`
- `PUT /api/auth/password` (authenticated, current password required)
- `POST /api/auth/totp/setup`, `POST /api/auth/totp/verify` (authenticated)
- `DELETE /api/auth/totp` (authenticated; another factor must remain)
- `GET /api/auth/passkeys`, `DELETE /api/auth/passkeys/{id}` (authenticated; another factor must remain)
- `PATCH /api/auth/passkeys/{id}` (authenticated; names a passkey after recent MFA verification)
- `POST /api/auth/passkeys/register/begin`, `POST /api/auth/passkeys/register/finish` (authenticated)
- `POST /api/auth/passkeys/login/begin`, `POST /api/auth/passkeys/login/finish` (password-authenticated session)
- `GET|POST /api/users`, `PUT /api/users/{id}` (admin only)

Stock-sensitive additions can return `409` with per-event quantities and eligible individual booking lines. To resolve, retry the same request with `"resolve":"remove_from_events"` and the selected `"packing_line_ids"`; otherwise no change is committed.
