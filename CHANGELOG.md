# Changelog

All notable changes to Kontenara are documented in this file.
The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/)
and this project adheres to [Semantic Versioning](https://semver.org/).

## [2.1.0] - 2026-12-30

### Added
- Brand identity: the application is renamed **Kontenara** (was ContentGen).
- New SVG logo and favicon: a four-point sparkle (AI) above three text lines
  (content) on a cyan→indigo→purple gradient tile. The favicon is a simplified,
  thicker variant optimised for 16–32 px. Both are embedded and served at
  `/static/logo.svg` and `/static/favicon.svg`; the sidebar and sign-in page
  now use the logo image instead of the old inline icon.

### Changed
- Go module path renamed from `contentgen` to `kontenara`; the built binary is
  now `kontenara` (Docker, Makefile and devwatch updated).
- Default database name changed to `kontenara`; default Prometheus metric
  names now use the `kontenara_` prefix.
- package name in `web/package.json` renamed to `kontenara-web`.

### Added — data compatibility
- On first start, if the old `contentgen` database exists and the new
  `kontenara` database does not, its tables are cloned into `kontenara`
  automatically (only when the destination tables are empty), so existing
  admins, content and providers keep working. Setting `DB_NAME=contentgen`
  keeps using the old database without copying.

## [2.0.1] - 2026-12-30

### Fixed
- Audit log page failed with `Error 1054: Unknown column 'username'` on
  databases created before v2: the `username` and `ip` columns and the
  `idx_activity_action` index were only present in the `CREATE TABLE`
  definition, so existing installations never received them. They are now
  added by the idempotent migration, and the audit search also matches IP.

## [2.0.0] - 2026-12-30

### Added
- **Multi-user accounts with roles**: `users` table with `admin` and `editor`
  roles, user management page, optional self-registration and per-user monthly
  quotas. Providers, users, settings and the audit log are admin-only.
- **Two-factor authentication** (TOTP, RFC 6238) with encrypted secrets, setup
  flow and a two-step login.
- **Password management**: change password from Settings (invalidates other
  sessions) and one-time password reset links.
- **Audit log viewer** with search, action and date-range filters, pagination,
  plus user and source IP on every audit entry.
- **Content templates**: 8 built-in prompt templates with automatic format and
  tone selection.
- **SEO helper**: suggested meta title, meta description and keywords.
- **Export**: content as Markdown, HTML, PDF or plain text and copy-to-clipboard.
- **Streaming generation** over Server-Sent Events (`/api/generate/stream`),
  with optional save of the streamed result.
- **Refine with AI** on an existing article with an instruction.
- **Tags and folders** for content and media, tag filtering and full-text
  search across title, body, tags and folder.
- **Live job progress**: progress bar, auto-refresh polling, retry of failed
  jobs and a jobs panel on video/audio pages.
- **Provider pricing and cost estimation**: per-model price table, estimated
  cost per generation and a usage ledger with token counts.
- **Reference image upload** for image-to-video providers.
- **Async task polling** for Runway and Stability (task ID polling, automatic
  media download, configurable poll interval and timeout).
- **Scheduled publishing** to external webhook endpoints with optional bearer
  token/extra headers, a 10-second scheduler loop, publication history and
  failure recording.
- **Rate limiting** for generation endpoints, request body size limits and a
  **Prometheus `/metrics` endpoint** (process uptime, HTTP counters and
  durations, table row counts).
- **Dockerfile and docker-compose** (MySQL 8 + app) and new Makefile targets
  (`test-integration`, `docker-build`, `docker-up`, `docker-down`).
- **Integration tests** against MySQL (skipped when `CG_TEST_MYSQL` is unset)
  and unit tests for TOTP, templates, SEO, export, rate limiting, metrics and
  cost estimation.

### Added
- `.env.example` with every supported environment variable, documented inline,
  plus `make env` / `make run-env` helpers. `MAX_UPLOAD_MB` is now also read
  from the environment (previously flag-only).

### Changed
- Sessions now reference `users` instead of `admins`; existing admin accounts
  are copied automatically by the migration.
- The sidebar gains Links for Scheduled Publishing, Audit Log and Users (admin).
- Settings page includes registration toggle, password change, 2FA, and usage.
- Provider form gains timeout, retries, poll interval and model prices.

### Fixed
- Tags entered with leading spaces were not stripped of `#`.
- Table creation order so `sessions` can reference `users` on a fresh database.
- Editor accounts can now sign in (session foreign key points to `users`).

## [1.0.0] - 2026-12-30

### Added
- **Authentication**: admin login with bcrypt password hashing, server-side
  sessions stored in MySQL, CSRF protection, login rate limiting and secure
  HttpOnly cookies.
- **Dashboard**: modern Tailwind CSS dashboard with statistics, quick-create
  shortcuts, recent content/media and activity feed.
- **Content Generator**: generate blog posts, news articles and long-form
  articles from a prompt; create, edit, view and delete content; search.
- **Video Generator**: generate video clips asynchronously through a job
  queue; list, play and delete generated videos.
- **Audio Generator**: text-to-speech generation through the job queue;
  list, play and delete generated audio.
- **AI Providers**: support for cloud providers (OpenAI, Anthropic, Gemini,
  Runway, Stability AI, ElevenLabs) and local providers (Ollama, local video
  and local TTS servers). Each provider can be enabled/disabled independently.
- **Secure settings**: provider API keys are encrypted at rest with
  AES-256-GCM, masked in responses and never exposed to the browser; a key is
  loaded from `APP_ENCRYPTION_KEY` or generated in `data/master.key`.
- **Provider presets**: one-click presets for common providers, plus a
  connection test endpoint.
- **Internationalization**: English (default) and Bahasa Indonesia with a
  language switcher that persists in a cookie.
- **Theme**: light/dark/system appearance, defaulting to the system setting.
- **Settings**: workspace name, default generation language, appearance and
  language preferences.
- **Developer tooling**: `tools/devwatch` for rebuild-and-restart on file
  changes and a Makefile with `build`, `run`, `watch`, `dev`, `css`, `test`.
- **Database**: idempotent MySQL 8 migrations for admins, sessions, providers,
  contents, assets, jobs, settings and activity logs.
- **Documentation**: README, TODO and this CHANGELOG.

### Security
- Content Security Policy, `X-Frame-Options`, `X-Content-Type-Options` and
  referrer policy headers on all responses.
- Media files are served through an authenticated handler with path traversal
  protection.
- All state-changing endpoints require a CSRF token.
