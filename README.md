# Spill — Social Media Platform API

> Looking for setup instructions, environment variables, architecture details, and the API reference? See [`guide.md`](guide.md).

---

## Project Name

**Spill — Social Media Platform API**

---

## Project Idea

Spill is a full-stack social media platform consisting of a **Go + PostgreSQL 16** REST API backend (clean **MVC** architecture) and a **front-end web client** *(currently under development on a separate branch, pending merge)*. It is designed to deliver core social networking capabilities without relying on external caches or password storage:

- **Passwordless Authentication:** Email OTP verification with HMAC-hashed codes, HS256 JWT access/signup tokens, and rotating refresh tokens.
- **Social Graph & Feeds:** User profiles, follow/unfollow relationships, and keyset-paginated home feeds.
- **Content & Engagement:** Creating, updating, and deleting posts, likes, shares, and comments with trigger-maintained engagement counters.
- **Media Uploads:** Presigned object storage upload workflow with server-side MIME type (`jpeg`, `png`, `webp`) and file size validation.
- **Full-Text Search:** Powered by **Elasticsearch 8** (with `english` analyzer stemming, prefix username matching, real-time write hooks, and startup bulk backfill), with automatic fallback to native PostgreSQL `tsvector` GIN and `text_pattern_ops` indexes when `ELASTICSEARCH_URL` is unset.
- **Front-End Client:** Interactive UI consuming the REST API for authentication, feed browsing, posting, media uploads, and search *(not yet merged into this branch)*.

---

## Team Members

| # | Name |
|---|---|
| 1 | Amgad Emara |
| 2 | Mohammed Tamer |
| 3 | Eman Osama |
| 4 | Ahmed Atif |
| 5 | Omar Abd ElSalam |
| 6 | Youmna Said |

---

## Instructor

- **Instructor:** Hesham Mohammed

---

## Work Plan

| Phase | Milestone | Key Deliverables | Status |
|---|---|---|---|
| **Phase 1** | Requirements & System Design | Functional requirements, ER diagram, MVC architecture, Mermaid diagrams, OpenAPI 3.0 spec | ✅ Completed |
| **Phase 2** | Database & Authentication | PostgreSQL 16 schema (`000001_init`), RLS policies, triggers, passwordless OTP + JWT auth flow | ✅ Completed |
| **Phase 3** | Core Social & Media Features | User profiles, follow graph, posts, keyset-paginated feed, likes, shares, comments, presigned asset uploads | ✅ Completed |
| **Phase 4** | Search, Validation & Middleware | Elasticsearch + PostgreSQL full-text & prefix search, service-layer validation, request size limits, auth/logging/recovery middleware | ✅ Completed |
| **Phase 5** | Backend Testing, Verification & Docs | Unit, repository, controller, and E2E tests (`testcontainers-go`), `EXPLAIN ANALYZE` benchmarks, security audit, traceability matrix | ✅ Completed |
| **Phase 6** | Front-End Development & Integration | Front-end UI implementation, API integration, and merging into the main repository | 🚧 In Progress (Not Merged Yet) |

---

## Roles & Responsibilities

| Team Member | Role | Responsibilities |
|---|---|---|
| **Amgad Emara** | Team Lead & Backend Architect | System design, MVC architecture, core routing, JWT/OTP authentication, and integration coordination |
| **Mohammed Tamer** | Database & Performance Engineer | PostgreSQL schema design, migrations, triggers, RLS policies, GIN/B-tree indexing, and `EXPLAIN ANALYZE` query tuning |
| **Eman Osama** | DevOps & Testing | Environment configuration, Docker/testcontainers setup, CI/verification workflows, and automated testing |
| **Ahmed Atif** | Front-End Engineer | Front-end UI architecture, component development, and REST API integration |
| **Omar Abd ElSalam** | Documentation & Testing | System documentation, OpenAPI/Bruno API docs, traceability matrix, and unit/integration testing |
| **Youmna Said** | QA, Testing & Front-End | Quality assurance, end-to-end & regression testing, `cmd/verify` validation, and front-end UI support |

---

## KPIs (Key Performance Indicators)

| Category | Metric | Target | Achieved |
|---|---|---|---|
| **Functional Completeness** | Requirements traceability (`docs/traceability.md`) | 100% of planned requirements | **27 / 27 (100%)** |
| **Security Compliance** | Security checklist audit (`docs/security-checklist.md`) | 0 critical vulnerabilities | **8 / 8 checks passed** |
| **Query Performance** | Critical SQL queries (`docs/perf/README.md`) | < 10 ms execution time | **< 1 ms** (Feed, Profile, Search, Username prefix) |
| **Test Reliability** | Automated test suite (`go test -race -count=1 ./...`) | 100% passing, 0 race conditions | **All packages passing, 0 failures** |
| **Migration Integrity** | Schema round-trip (`DOWN` → `UP`) | Clean rollback & restore | **10 tables restored cleanly** |
| **API & Docs Coverage** | Specs, diagrams, and client collections | Full documentation | **OpenAPI 3.0, Bruno collection, 11 diagrams** |
| **Front-End Integration** | UI implementation & branch merge | Merged & integrated with backend API | **In progress (pending merge)** |

---

## Project Files

| Path | Description |
|---|---|
| [`guide.md`](guide.md) | Developer setup guide, environment variables, architecture overview, and API surface |
| [`cmd/main.go`](cmd/main.go) | Application entry point (config, database pool, router wiring) |
| [`cmd/seed/main.go`](cmd/seed/main.go) | Database seed script for sample data |
| [`cmd/verify/main.go`](cmd/verify/main.go) | Automated migration round-trip, security check, and performance benchmark runner |
| [`internal/auth/`](internal/auth/) | JWT generation/verification and OTP HMAC hashing |
| [`internal/config/`](internal/config/) | Environment configuration loader |
| [`internal/controllers/`](internal/controllers/) | HTTP handlers for auth, users, posts, interactions, assets, and search |
| [`internal/db/`](internal/db/) | PostgreSQL `pgxpool` connection helper |
| [`internal/elasticsearch/`](internal/elasticsearch/) | Elasticsearch 8 REST client (index lifecycle, `_bulk` backfill, CRUD, and search) |
| [`internal/mailer/`](internal/mailer/) | OTP email delivery (SMTP / Mailpit) |
| [`internal/middleware/`](internal/middleware/) | Auth (`RequireAuth`, `OptionalAuth`), recovery, logging, and body size limit middleware |
| [`internal/models/`](internal/models/) | Domain models and SQL repositories |
| [`internal/routes/`](internal/routes/) | HTTP route definitions (`gorilla/mux`) |
| [`internal/services/`](internal/services/) | Business logic and input validation |
| [`internal/storage/`](internal/storage/) | Object storage client for presigned uploads |
| [`internal/views/`](internal/views/) | Response DTOs and mappers |
| [`migrations/`](migrations/) | PostgreSQL schema up/down migration scripts (`000001_init`) |
| [`tests/e2e/`](tests/e2e/) | End-to-end API lifecycle tests |
| [`docs/`](docs/) | System design, OpenAPI spec (`openapi.yaml`), Bruno collection (`api/`), traceability, security checklist, and perf reports |
| [`assets/diagrams/`](assets/diagrams/) | 11 Mermaid architecture and flow diagrams (`.mmd`, `.svg`, `.png`) |
| [`scripts/`](scripts/) | Diagram export script (`export_diagrams.py`) and SQL seed helper (`seed.sql`) |
| [`.env.example`](.env.example) | Template of required environment variables |
| [`docker-compose.yml`](docker-compose.yml) | Local stack (PostgreSQL 16, Elasticsearch 8, Mailpit, Prometheus, Go API) |
| [`Makefile`](Makefile) | Common targets (`run`, `seed`, `verify`, `test`, `lint`, `fmt`, `build`) |
| `frontend/` *(pending merge)* | Front-end application (currently on a separate branch, not yet merged) |
