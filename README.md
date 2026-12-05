# PAMS — Payments Audit Management System

Multi-tenant, record-only point-of-sale audit app. Product spec: [SPECS.md](SPECS.md).

- `server/` — Go API (chi, MongoDB driver v2). Application code is under `server/internal/`.
- `web/` — React 19 + TypeScript + Vite + Mantine, with TanStack Query and React Router.

## Prerequisites

- Go 1.27+
- Node 24 (pinned in `.nvmrc`; `nvm use` in the repo root). The Makefile's web targets pick it up automatically.
- A MongoDB Atlas cluster (the free tier is fine for development)

## Run it

```sh
cp server/.env.example server/.env   # then set MONGODB_URI, JWT_SECRET, MONGODB_TEST_URI
(cd web && nvm use && npm install)

make api    # API on http://localhost:8080   (creates collections + indexes on startup)
make web    # app on http://localhost:5173   (proxies /api to :8080)
```

Open http://localhost:5173/signup to create an organization; you become its Owner.

The Atlas URI needs a `/` before the options: `...mongodb.net/?retryWrites=true&w=majority`.
The API checks for this on startup.

Optional:

```sh
make seed                            # org "Demo Café": owner/manager/cashier/auditor @demo.pams.local,
                                     # plus sample items and customers
make superadmin EMAIL=ops@example.com
```

## Tests

```sh
make check              # Go vet + unit tests, web typecheck + lint + tests; no database needed
make test-integration   # also runs API flows against MONGODB_TEST_URI
make purge-test-dbs     # empty pams_test_*/pams_e2e_* databases left by interrupted runs
```

Integration tests create a uniquely named `pams_test_*` database and remove it by dropping its
collections, since Atlas application users usually can't run `dropDatabase`.

## Access control

Authorization checks **permissions**, never role names. Each org has four system roles
(Admin, Manager, Cashier, Auditor), and admins can add custom roles. A user's
permissions are the union of their roles. The person who signs up becomes the org
**Owner**: they always hold every permission, and ownership can be transferred.
Platform **super admins** are created only through `pamsctl` and can reach only
`/api/v1/platform/*`, never tenant data. The permission catalog lives in
[server/internal/authz/permissions.go](server/internal/authz/permissions.go); the web
app mirrors it in [web/src/api/types.ts](web/src/api/types.ts) and gates navigation via
[web/src/app/nav.ts](web/src/app/nav.ts).

Sessions: a 15-minute access JWT and a 30-day rotating refresh token, both in HttpOnly
cookies. Logout and disabling a user take effect immediately.

## API (so far)

| Method | Path | Notes |
|---|---|---|
| POST | `/api/v1/auth/signup` | creates org + system roles + owner; sets cookies |
| POST | `/api/v1/auth/login` | sets `pams_at` (access) and `pams_rt` (refresh) HttpOnly cookies |
| POST | `/api/v1/auth/refresh` | rotates the refresh token |
| POST | `/api/v1/auth/logout` | revokes the session |
| GET | `/api/v1/me` | user, org, effective permissions, `isOwner` |
| GET | `/api/v1/permissions` | permission catalog |
| GET | `/api/v1/customers?search=&after=&limit=` | `customers:read`. Without `search`: pages by slug (`nextCursor`). With it: word-prefix match on name/slug, then customers associated with a match |
| POST | `/api/v1/customers` | `customers:create`. `{displayName, slug?, tags?, associationIds?}`. Omitted slug: server picks a free one (`-2`, `-3`…). Taken slug: 409 with `details.suggestion` |
| GET | `/api/v1/customers/{id}` | `customers:read` |
| PATCH | `/api/v1/customers/{id}` | `customers:update`. A rename re-derives the slug and refreshes association snapshots |
| GET | `/api/v1/items?search=&group=&tag=&after=&limit=` | `items:read` |
| GET | `/api/v1/items/facets` | `items:read`. Groups and tags in use, with counts |
| POST | `/api/v1/items` | `items:write`. `{name, price, group, tags?}`; price in minor units; slug always from the name, so names are unique ignoring case/punctuation |
| GET / PATCH | `/api/v1/items/{id}` | `items:read` / `items:write` |
| DELETE | `/api/v1/items/{id}` | `items:delete`. Hard delete; transactions keep their own snapshot |

Every create, update and delete of a customer or item writes an `audit_logs`
entry (with before/after documents) in the same transaction as the change.
Another org's ids behave exactly like missing ones (404).
