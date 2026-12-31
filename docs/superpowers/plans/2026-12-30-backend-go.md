# Tasky Backend Go Implementation Plan

> **For agentic workers:** use task-by-task implementation and tests; retain Node reference until parity is verified. No merge to main or deployment.

**Goal:** Runtime Go equivalent to existing backend, preserving Python docengine.
**Architecture:** New Go module apps/api-go; standard HTTP server and domain packages, interfaces for Supabase, LLM and Python. All old and isolated V2 endpoints have parity checks.
**Tech Stack:** Go 1.26+ (local verified 1.27.5), PostgreSQL/Supabase REST/RPC/Storage, existing Python 3.11+ docengine, Next.js unchanged.
**Spec:** docs/superpowers/specs/2026-12-30-backend-go-design.md

## Checklist (update with evidence)
- [x] Confirm main base a7b9a49, separate checkout and Go toolchain.
- [x] Inventory route/contract matrix and baseline Node/Python/web tests (507 Node, 33 web, 110 Python; no production).
- [x] HTTP foundation: net/http routing, health, CORS/security headers, rate limits, limits and error contracts; no unimplemented route may silently succeed.
- [x] Port project catalog, chat persistence, Storage and workspace cache with isolation, mandatory Supabase and existing SQL/RPC intact; compare mocked HTTP contracts and concurrency.
- [ ] Port V2 session verification, organizations, invitations, catalog and private chat/file routes; preserve opt-in boundary, safe download and BL_estado checks. Review all DB changes before touching existing SQL.
- [ ] Port config/providers, OpenRouter/NVIDIA streaming, capabilities, model catalog and error/retry behavior; ChatGPT OAuth/PKCE/JWT refresh/revocation/Responses parity with mocked issuer, no tokens in logs.
- [ ] Port context extraction, previews, history summaries, budgeting, retrieval/BM25 and file safety; preserve Python as document engine and specialized format helper when necessary. Use fixtures.
- [x] Port docengine CLI bridge and versioning (stdin JSON, stdout bytes, timeout, error, atomic save); leave Python builders unchanged.
- [ ] Port chat orchestration, SSE, tools, cancellation, regenerate, attachment rules, context ordering and output validation; never execute a provider in tests without explicit approval.
- [x] Port import/inventory maintenance utilities as needed (read-only/dry-run; no real historical import).
- [x] Integrate all HTTP routes, mandatory Supabase startup and opt-in lab; adapters for existing frontend; same status/JSON/SSE files and security.
- [ ] Docker and local startup points; Go runtime only for API, Python for docs, Node for Next UI. Keep staging rollback via explicit selection until parity passed.
- [ ] Independent root QA: exact HTTP responses, simulated provider E2E, doc bytes/preview, access revocations, concurrency, `go test -race ./...`, vet, build, web tests & local integration. Measure representative cold/hot endpoints; no real DB rows.
- [ ] Review all unported behaviors, security and performance; ready branch only if verified. Publish branch for review after approval or explicit request; do not merge by default.

## Review Focus
JWT and org isolation / inactive parent; path traversal/encoded paths and upload limits; broken SSE disconnect/cancellation and retries; destructive file/path actions versus soft deletes; secrets and provider concurrency; no unnoticed local data fallback; Python errors/timeouts; evidence of actual Go behavior, not proxying Node.

## Legacy HTTP route registration inventory (source apps/api/src/index.js)

Checked means route registered and verified against source inventory, not exhaustive behavioral equivalence.

- [x] `GET /health`
- [x] `GET /api/provider`
- [x] `POST /api/provider`
- [x] `POST /api/provider/keys`
- [x] `GET /api/models`
- [x] `GET /api/chatgpt/status`
- [x] `POST /api/chatgpt/login`
- [x] `POST /api/chatgpt/login/cancel`
- [x] `POST /api/chatgpt/logout`
- [x] `POST /api/chatgpt/account`
- [x] `GET /api/status`
- [x] `POST /api/setup`
- [x] `PATCH /api/model`
- [x] `GET /api/projects`
- [x] `POST /api/projects`
- [x] `GET /api/projects/:id/tree`
- [x] `GET /api/projects/:id/file`
- [x] `POST /api/projects/:id/file`
- [x] `DELETE /api/projects/:id/file`
- [x] `GET /api/projects/:id/areas`
- [x] `PUT /api/projects/:id/areas`
- [x] `DELETE /api/projects/:id/chat`
- [x] `DELETE /api/projects/:id/area`
- [x] `POST /api/projects/:id/upload`
- [x] `GET /api/projects/:id/download`
- [x] `GET /api/projects/:id/preview`
- [x] `GET /api/projects/:id/generated`
- [x] `POST /api/projects/:id/generate`
- [x] `POST /api/projects/:id/add-to-history`
- [x] `GET /api/projects/:id/generated-history`
- [x] `GET /api/projects/:id/rules`
- [x] `PUT /api/projects/:id/rules`
- [x] `POST /api/projects/:id/tasks`
- [x] `POST /api/projects/:id/complete`
- [x] `GET /api/projects/:id/chatlog`
- [x] `POST /api/projects/:id/chat`

V2 routes are isolated from legacy startup and need their own parity checks in apps/api/src/identidad/.

## Checkpoint 2026-12-30 (Colombia)
- Integrated main server is gated by TASKY_GO_EXPERIMENTAL=1, mandatory Supabase and loopback only.
- Independently ran baseline 507 Node, 33 web, 110 Python; Go integrated synthetic chat test, identity/storage/document modules, 38 Node-vs-Go project HTTP contract cases and three Node-generated document preview/extract fixtures verified.
- Docker target and isolated compose added, not executed: Docker CLI is unavailable in this environment.
- In progress: incremental chat SSE, advanced chat fidelity, ChatGPT local OAuth and Responses. Never mark the migration complete until integrated race/vet/build and real disposable stack validation. No production writes or deployment.

## Latest independent QA
- 209 Go tests/subtests, 13 packages, race/vet/static build passed.
- Actual PostgreSQL/PostgREST + real browser exercised chat, generation, download, reload, and logical revocation, with IA/object storage simulated.
- Docker target still not executed; no default switch, no real IA/auth/Storage, no deploy.
