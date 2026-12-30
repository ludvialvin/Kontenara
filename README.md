# Kontenara — AI Content Studio

<p>
  <img src="internal/ui/assets/logo.svg" alt="Kontenara" width="72" height="72">
</p>

Kontenara is a self-hosted AI content generation workspace built with **Go**
and **Tailwind CSS**, backed by **MySQL 8**. The name combines *konten* (content) and *nara* / *aksara* (writing,
letters) — a studio for generating written and media content. It lets a single administrator
generate text content (blog posts, news articles, long-form pieces), videos
and audio from cloud or local AI providers — all from a modern dashboard with
dark mode and English / Bahasa Indonesia localization.

---

## Features

| Area | Capability |
|------|-----------|
| **Dashboard** | Statistics for content, videos, audio and providers; quick-create shortcuts; recent content/media; activity feed. |
| **Content Generator** | Generate blog posts, news and long-form articles from a prompt. Create, edit, view, search and delete content. |
| **Video Generator** | Generate video clips from a prompt via an asynchronous job queue. Play and delete results. |
| **Audio Generator** | Text-to-speech generation via the job queue. Play and delete results. |
| **AI Providers** | Cloud providers (OpenAI, Anthropic, Gemini, Runway, Stability AI, ElevenLabs) and local providers (Ollama, local video/TTS servers). Add, edit, delete, test connection, and enable/disable each provider. |
| **Security** | bcrypt admin login, server-side sessions, CSRF protection, login rate limiting, AES-256-GCM encryption of provider API keys, security headers. |
| **Appearance** | Light / Dark / System theme (default follows the system), persisted per browser. |
| **Localization** | English (primary) and Bahasa Indonesia with a language switcher. |
| **Settings** | Workspace name, default generation language, self-registration toggle, password change, two-factor authentication (TOTP), usage and cost view. |
| **Multi-user** | Admin and editor roles, user management, monthly generation quotas. |
| **Audit log** | Searchable, filterable, paginated log of every significant action with user and IP. |
| **Scheduled publishing** | Publish content to an external webhook URL at a chosen time, with history. |
| **Streaming & refine** | Live token streaming (SSE) and AI refinement of existing articles. |
| **Templates & SEO** | 8 prompt templates, automatic meta title/description/keyword suggestions. |
| **Export** | Markdown, HTML, PDF and plain-text export. |
| **Tags & folders** | Organise content and media, filter by tag. |
| **Metrics & limits** | Prometheus `/metrics`, per-API rate limiting, body size limits. |

## Tech stack

- **Go 1.26** — standard `net/http` router (method + path patterns), `html/template`.
- **MySQL 8** — `github.com/go-sql-driver/mysql`.
- **Tailwind CSS v4** — built with the standalone CLI (`@tailwindcss/cli`).
- **x/crypto/bcrypt** — password hashing.
- No frontend framework; a small vanilla JS layer in `internal/ui/assets/app.js`.

## Project structure

```
.
├── cmd/server/            # application entry point
├── internal/
│   ├── auth/              # password hashing & token helpers
│   ├── config/            # flags & environment configuration
│   ├── database/          # MySQL connection, migrations, repositories
│   ├── general/           # shared domain types
│   ├── generator/         # text/video/audio generation orchestration
│   ├── httpapi/           # HTML pages + JSON API handlers
│   ├── i18n/              # EN/ID message catalogs
│   ├── job/               # asynchronous job queue (video & audio)
│   ├── provider/          # provider presets & HTTP connectors
│   ├── secret/            # AES-256-GCM credential encryption
│   └── ui/                # templates, assets (embedded)
├── tools/devwatch/        # rebuild-and-restart watcher for development
├── web/                   # Tailwind entry CSS and npm scripts
├── uploads/               # generated media files (runtime)
├── Dockerfile
├── docker-compose.yml
├── Makefile
├── CHANGELOG.md
├── TODO.md
└── README.md
```

## Requirements

- Go 1.26+
- Node.js 20+ and npm (for Tailwind CSS build)
- MySQL 8 reachable from the app

The development environment used to build this project provides a MySQL 8
container named `mysql81` with `root` / `mysql` credentials on port `3306`.

## Getting started

### 1. Configure

Copy the example environment file and adjust it:

```bash
cp .env.example .env
```

The binary reads **process environment variables** (and command-line flags).
It does **not** parse `.env` by itself, so load it into your shell first:

```bash
set -a && source .env && set +a && make run
```

`docker compose` reads `.env` automatically, so no extra step is needed there.

Precedence: **flag > environment > default**.

| Variable | Flag | Default | Purpose |
|----------|------|---------|---------|
| `ADDR` | `-addr` | `:8080` | HTTP listen address |
| `DB_HOST` | `-db-host` | `mysql81` | MySQL host |
| `DB_PORT` | `-db-port` | `3306` | MySQL port |
| `DB_NAME` | `-db-name` | `kontenara` | Database name (created automatically; authoritative) |
| `DB_USER` | `-db-user` | `root` | MySQL user |
| `DB_PASSWORD` | `-db-password` | `mysql` | MySQL password |
| `APP_ENCRYPTION_KEY` | — | auto (`data/master.key`) | AES-256-GCM key for API keys, 2FA secrets and publish headers (64 hex or base64 32 bytes) |
| `APP_SESSION_KEY` | — | built-in default | Secret used to sign the temporary 2FA cookie |
| `COOKIE_SECURE` | `-secure-cookies` | `false` | Require HTTPS for session cookies |
| `UPLOAD_DIR` | `-uploads` | `uploads` | Directory for generated media and reference images |
| `MAX_UPLOAD_MB` | `-max-upload-mb` | `64` | Request body / upload size limit in MB |
| `ADMIN_USERNAME` | — | `admin` | Seeded administrator username (first start only) |
| `ADMIN_PASSWORD` | — | `admin12345` | Seeded administrator password (first start only) |
| `OLLAMA_URL` | — | `http://localhost:11434` | Default local Ollama endpoint value |

> **Note:** AI provider settings (name, base URL, model, API key) are **not**
> configured through environment variables — they are managed from the
> *AI Providers* page and stored encrypted in MySQL.

> **Production tip:** set `APP_ENCRYPTION_KEY` (e.g. `openssl rand -hex 32`),
> a strong `APP_SESSION_KEY`, `COOKIE_SECURE=true`, and change the default
> administrator password.

### 2. Build and run

```bash
# Build Tailwind CSS + binary, then run on :8080
make build
make run
```

Or build without the Makefile:

```bash
cd web && npm install && npm run build:css && cd ..
go build -o kontenara ./cmd/server
./kontenara -addr :8080
```

On first start the application:

1. creates the database and all tables (idempotent migrations),
2. creates the default administrator `admin` / `admin12345` if no admin exists,
3. generates `data/master.key` for API key encryption when no key is provided.

Open <http://localhost:8080> and sign in.

### 3. Development with devwatch

`devwatch` watches `.go`, `.html`, `.css`, `.js` and `.svg` files, rebuilds the
server and restarts it automatically; a failed build keeps the previous server
running.

```bash
make watch   # rebuild Go/templates on change (CSS built once at start)
make dev     # Tailwind CSS watch + devwatch together (recommended)
```

Or directly:

```bash
go run ./tools/devwatch -addr :8080
```

## Using AI providers

1. Open **AI Providers** in the sidebar and click **Add provider**.
2. Pick a preset (for example *OpenAI*, *Anthropic*, *Ollama (Local)*,
   *Runway*, *ElevenLabs*) or fill the fields manually.
3. Set **Capability** (text/video/audio), **Hosting** (cloud/local),
   **Base URL**, **Default model** and, for cloud providers, the **API key**.
4. Toggle the switch on a provider card to enable or disable it.
5. Use **Test connection** to verify reachability.

A provider may serve more than one capability through the
*Other capabilities* field (comma-separated: `text, video, audio`).

`Auto (first enabled)` in the generation forms selects the first enabled
provider that supports the requested capability.

### Security of provider settings

- API keys are encrypted with AES-256-GCM before being stored in MySQL
  (`providers.api_key_cipher`). The key comes from `APP_ENCRYPTION_KEY` or is
  generated once into `data/master.key` (permissions `0600`).
- API keys are never returned to the browser. The UI only shows a masked hint
  (first 4 and last 4 characters).
- Leaving the API key field blank while editing keeps the existing key;
  ticking *Remove the stored API key* deletes it.

## Using the v2 features

### Multi-user & roles
- **Admin** can manage providers, users, global settings and the audit log.
- **Editor** can generate, edit and delete content/media and schedule publishing.
- Enable **Allow self-registration** in *Settings → General* to let visitors
  create editor accounts from the sign-in page.
- Set a **monthly quota** per user in *Users*; generation endpoints return
  `429` once the quota is reached (0 = unlimited).

### Two-factor authentication
Open *Settings → Two-factor authentication → Set up 2FA*, add the secret to an
authenticator app and confirm the 6-digit code. On the next sign-in, after the
password you will be asked for the code. The secret is encrypted with the same
AES-256-GCM key as provider API keys. Disable 2FA from the same panel using
your password and a current code.

### Password reset
Use *Forgot password?* on the sign-in page. In this build (no mail server) the
one-time reset link is shown directly after submitting the username. Set up an
email or webhook delivery if you deploy publicly.

### Content templates, SEO and export
- Choose a **Template** in the content form (e.g. *SEO outline*, *Product review*).
- On the content detail page, **Auto-suggest** fills meta title/description and
  keywords; **Refine with AI** rewrites the article from an instruction.
- **Export** buttons download Markdown, HTML, PDF or text.
- Tick **Stream response** before generating to see the text arrive live.

### Live job progress
Video and audio pages show a job panel with progress bars. The browser polls
`/api/jobs` every few seconds, and failed jobs offer a **Retry** button.
Provider pricing (per 1M tokens / per video / per second) can be set in the
provider form to estimate cost on jobs and on the dashboard.

### Scheduled publishing
*Scheduled Publishing* lets you pick a content item, a target webhook URL, a
time and optional Bearer token or extra headers. The scheduler checks every 10
seconds and POSTs JSON `{id,title,body,format,language,tags,meta_title,
meta_description,keywords,published_at}`. Results (HTTP status and response)
are stored and shown as history. Auth headers are encrypted at rest.

### Reference images & async providers
Video forms accept an optional reference image (PNG/JPEG/WebP, max 10 MB) for
image-to-video providers. Runway and Stability tasks are polled until done and
the resulting media is downloaded and stored locally.

### Rate limits & metrics
Generation endpoints are limited to 120 requests per minute per session/IP
(HTTP 429 with `Retry-After`). Request bodies are limited by `-max-upload-mb`
(default 64 MB). Prometheus metrics are exposed at `/metrics`.

## Scripts

| Command | Description |
|---------|-------------|
| `make build` | Build Tailwind CSS and the server binary |
| `make run` | Build and run on `:8080` |
| `make watch` | Rebuild Go/templates on change via `devwatch` |
| `make dev` | Tailwind watch + `devwatch` |
| `make css` | Install npm deps and build `internal/ui/assets/app.css` |
| `make test` | Run all Go tests |
| `make vet` | Run `go vet ./...` |
| `make fmt` | Run `gofmt -w .` |
| `make tidy` | Run `go mod tidy` |
| `make test-integration` | Run MySQL integration tests (uses `kontenara_test`) |
| `make clean` | Remove binaries and watcher build output |
| `make docker-build` | Build the app image |
| `make docker-up` | Start MySQL and the app with docker-compose |
| `make docker-down` | Stop the compose stack |

## Database schema

| Table | Purpose |
|-------|---------|
| `admins` | Administrator accounts (bcrypt hashes) |
| `sessions` | Server-side sessions (hashed tokens, CSRF tokens, expiry) |
| `providers` | AI provider configuration (encrypted API keys) |
| `contents` | Generated text content |
| `assets` | Generated video/audio files metadata |
| `jobs` | Asynchronous generation queue state |
| `settings` | Global application settings |
| `activity_log` | Audit trail of user actions (user, IP, filters) |
| `users` | Accounts with roles, enabled flag, quotas, 2FA secret |
| `password_resets` | One-time password reset tokens |
| `user_usage` | Monthly generation call counters per user |
| `usage_ledger` | Token and cost ledger per generation |
| `published_posts` | Scheduled publication attempts and results |

Migrations run automatically at startup and are idempotent.

## Testing

```bash
make test              # unit tests (no database required)
make test-integration  # MySQL integration tests against kontenara_test
make vet
```

`CG_TEST_MYSQL` controls the integration database DSN (default
`root:mysql@tcp(mysql81:3306)/kontenara_test?parseTime=true`). The test
database is created automatically and its tables are truncated between tests.

## Docker

```bash
docker compose up -d --build   # MySQL 8 + app on :8080
docker compose logs -f app
docker compose down
```

The compose file starts a `mysql:8.0` service with database `kontenara`,
root password `mysql`, and the app on port `8080`. Generated media and the
encryption key live in named volumes. Change `ADMIN_PASSWORD`,
`APP_SESSION_KEY` and `APP_ENCRYPTION_KEY` before exposing the stack.

## Upgrading from the previous name (ContentGen)

Kontenara is the same application previously shipped as *ContentGen*. The
default database name changed from `contentgen` to `kontenara`.

On first start, if `DB_NAME` is still the default (`kontenara`) and the old
`contentgen` database exists, Kontenara automatically clones its tables into
`kontenara` (data is copied only when the destination tables are empty) so
existing admins, content and providers keep working. To keep using the old
database without copying, set `DB_NAME=contentgen` explicitly.

The Go module path also changed to `kontenara`; binaries are now built as
`kontenara` (`make build`).

## Troubleshooting

- **`koneksi MySQL gagal`** — check `DB_HOST`, `DB_USER`, `DB_PASSWORD` and
  that MySQL is reachable on port 3306.
- **Generate fails with "no enabled provider"** — add or enable a provider
  with the matching capability in **AI Providers**.
- **Video/audio stays in queue** — check the server log for provider errors
  (invalid key, unreachable base URL, unsupported response format).
- **Styles missing after editing templates** — run `make css` (or `make dev`
  to keep Tailwind watching).
- **429 Too Many Requests on generate** — rate limit (120/min) or the user's
  monthly quota was exhausted; adjust the quota in *Users*.
- **Login asks for a 2FA code unexpectedly** — 2FA was enabled for that
  account; use the authenticator app or disable it from Settings after signing
  in with a code.
- **Integration tests skipped** — set `CG_TEST_MYSQL` (or use
  `make test-integration`).

## License

Internal project. See `LICENSE` if provided.
