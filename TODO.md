# TODO

Living list of ideas and follow-up work for Kontenara. Checked items are done.

## Done

### v1.0.0 — core application

- [x] Admin login with bcrypt hashing, MySQL-backed sessions, CSRF protection,
      login rate limiting and secure cookies
- [x] Dashboard with statistics, quick-create shortcuts, recent content/media
      and activity feed
- [x] Content generator: generate, edit, view, search and delete text content
- [x] Video generator with async job queue; list, play and delete
- [x] Audio generator (text-to-speech) with async job queue; list, play and delete
- [x] AI provider settings: name, base URL, API key (encrypted at rest),
      model, capability, hosting mode
- [x] Cloud provider presets (OpenAI, Anthropic, Gemini, Runway, Stability AI,
      ElevenLabs) and local provider presets (Ollama, local video/TTS)
- [x] Enable/disable toggle per provider
- [x] Connection test endpoint per provider
- [x] Dark / light / system theme (default follows the system)
- [x] English and Bahasa Indonesia languages with switcher
- [x] `tools/devwatch` watch mode and Makefile targets
- [x] README, CHANGELOG and TODO

### v2.0.0 — backlog completion

Content & writing
- [x] **Content templates**: 8 built-in prompt templates (blog post, news
      article, product review, SEO outline, social caption, how-to guide,
      listicle, translate & refine) selectable from the content form
- [x] **SEO helper**: one-click meta title, meta description and keyword
      suggestions derived from the article (no extra API call)
- [x] **Export**: download content as Markdown, HTML, PDF or plain text, plus
      copy-to-clipboard
- [x] **Streaming text generation**: live token output over Server-Sent Events
      (`/api/generate/stream`) with an option to save the streamed result
- [x] **Regenerate / refine**: re-run generation on an existing article with an
      instruction ("make it shorter", "translate to English")
- [x] **Folders/tags** for content and media, with tag filtering and search

Media & jobs
- [x] **Job progress UI**: live progress bar and auto-refresh polling for
      video/audio jobs without a manual page reload
- [x] **Provider pricing / token usage**: per-model price table per provider,
      estimated cost per job and a usage ledger
- [x] **Upload reference image** for image-to-video providers
- [x] **Async provider polling**: Runway and Stability task IDs are polled until
      the media is ready, then downloaded automatically
- [x] **Job retry** for failed video/audio jobs

Operations & security
- [x] **Multi-user accounts** with roles (admin/editor) and a registration
      toggle; editors cannot reach provider settings, users or audit log
- [x] **Password change** from Settings (invalidates other sessions) and
      **password reset** with one-time tokens
- [x] **Two-factor authentication** (TOTP, RFC 6238) with encrypted secrets
- [x] **Rate limiting** for generation endpoints and prompts size limits on
      request bodies
- [x] **Metrics endpoint** (`/metrics`) in Prometheus text format
- [x] **Audit log viewer** page with filters (query, action, date range) and
      pagination, recording user and source IP
- [x] **Monthly quotas** per user with usage counter
- [x] **Scheduled publishing** to external endpoints (webhook) with bearer/header
      auth, publication history and failure recording

Infrastructure & quality
- [x] **Automated integration tests** against MySQL (`make test-integration`),
      skipped automatically when `CG_TEST_MYSQL` is unset
- [x] **Dockerfile and docker-compose** for one-command deployment
- [x] CI-friendly targets in the Makefile (`test`, `test-integration`, `vet`,
      `fmt`, `docker-build`, `docker-up`, `docker-down`)

## Next

- [ ] **Rich text editor** (WYSIWYG) for content editing instead of raw markdown
- [ ] **Bulk actions** (select many, delete/export/tag in one go)
- [ ] **Content versioning**: keep a history of edits and refine runs
- [ ] **Image generation** as a fourth media capability
- [ ] **Prompt history & favourites** reusable across sessions
- [ ] **Team workspaces**: separate content libraries per workspace
- [ ] **Webhook notifications** on job completion (in addition to publishing)
- [ ] **S3 / object storage** backend for generated media
- [ ] **Provider failover**: automatically try the next enabled provider
- [ ] **CSV/XLSX export** of the audit log and usage ledger
- [ ] **Per-token budget alerts** and hard spending caps
- [ ] **SSO / OIDC** login in addition to local accounts
- [ ] **Backup/restore** command for database and uploads

## Known limitations

- Video/audio jobs run in-process (2 workers by default) and do not survive a
  restart; jobs left running are marked as failed on startup and can be retried
  from the UI. Durable, restart-safe scheduling is handled by the publish
  scheduler (it re-reads due jobs from MySQL every 10 seconds).
- Text generation through providers without streaming support falls back to a
  single response chunk delivered over the SSE channel.
- PDF export renders text-only content; complex markdown (tables, images) is
  simplified.
- The audit log grows without bound; use `PruneAudit` (retention) or a manual
  `DELETE` if it becomes large.
