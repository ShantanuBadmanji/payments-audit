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
                                     # sample items and customers, 4 sales today and a month of history
make superadmin EMAIL=ops@example.com
cd server && go run ./cmd/pamsctl seed-history -owner owner@demo.pams.local -days 29
                                     # backfill settled sales into an existing org (e.g. seeded earlier)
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
(Admin, Manager, Cashier, Server, Auditor), and admins can add custom roles. A user's
permissions are the union of their roles. The person who signs up becomes the org
**Owner**: they always hold every permission, and ownership can be transferred.
Platform **super admins** are created only through `pamsctl` and can reach only
`/api/v1/platform/*`, never tenant data. The permission catalog lives in
[server/internal/authz/permissions.go](server/internal/authz/permissions.go); the web
app mirrors it in [web/src/api/types.ts](web/src/api/types.ts) and gates navigation via
[web/src/app/nav.ts](web/src/app/nav.ts).

Sessions: a 15-minute access JWT and a 30-day rotating refresh token, both in HttpOnly
cookies. Logout and disabling a user take effect immediately.

Administration rules (the server enforces them; the UI explains them):

- **No escalation.** You can only put permissions you hold into a role, assign a
  role whose permissions you hold, and change or delete roles whose permissions
  you hold. You can't change, disable or reset the password of a user who can
  do anything you can't.
- **No lockouts.** Nobody changes their own roles or disables themselves. The
  owner can't be disabled and their roles can't be changed; transfer ownership
  first. Only the owner can change the owner's password, so an admin can't take
  over the owner account.
- **Users are disabled, never deleted** (`DELETE /users/{id}` disables), so
  everything they recorded keeps its author. Disabling or resetting a password
  signs the user out everywhere at once.
- **System roles are fixed.** Custom roles can be created freely; a role can be
  deleted only when nobody holds it. Role changes apply to its holders on their
  next request.
- **Ownership transfer** needs the owner's password and an active user; the
  previous owner keeps the Admin role. A platform admin can also transfer
  ownership, as recovery when an owner has lost access.
- **Suspension** (platform admins) blocks every user of the org at once without
  deleting anything; reactivation restores their sessions.
- User, role, settings, ownership and platform actions are all in the activity
  log. User entries never contain password hashes. Platform actions are logged
  in the org's activity log as "Name (platform)".

## API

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

| GET | `/api/v1/transactions?start=&end=&status=&customerId=&deprecated=&shortfall=&payment=&order=&after=&limit=` | `transactions:read`. `shortfall=open` lists orders with a request waiting for a cashier. `payment=CASH` or `UPI` lists orders paid that way, `payment=CREDIT` those paid partly or wholly with credit. Newest first, or oldest first with `order=oldest` (the Billing screen's pending queue). `start`/`end` are `YYYY-MM-DD` days in the org's timezone (inclusive); `status` matches transactions with a line in that state; deprecated ones are hidden unless `deprecated=include` or `only` |
| GET | `/api/v1/transactions/count?start=&end=&status=&customerId=&deprecated=&shortfall=&payment=` | `transactions:read`. `{"count": n}` for the same filters as the list, across all pages |
| POST | `/api/v1/transactions` | `transactions:create`. `{customerId, lines: [{itemId, quantity}], creditAmount?, paymentMethod}`. The server snapshots customer and items, merges repeated items, computes the total and copies the org currency. `creditAmount` pays part of the total from the customer's credit (409 if they have less); the sale records it as `creditApplied` and splits it across the lines (`creditShare`). `paymentMethod` (`CASH` or `UPI`) is how the rest was paid: required unless credit covers the whole total, and ignored then |
| GET | `/api/v1/transactions/{id}` | `transactions:read` |
| PATCH | `/api/v1/transactions/{id}` | `transactions:edit`. `{version, customerId?, lines?, paymentMethod?}`; `paymentMethod` corrects how the order was paid (audited; it can't be cleared) and is required when an edit gives an order paid entirely with credit something to pay; `lines` is the complete new list (`{lineId, quantity}` keeps a line, `{itemId, quantity}` adds one). An order only grows: quantities can be raised on PENDING lines and items added, but nothing is reduced or removed (409; close it as short instead). A stale `version` gets 409 with `details.currentVersion` |
| PATCH | `/api/v1/transactions/{id}/fulfillment` | `transactions:fulfill`. `{lines: [{lineId, status, from?}]}` with `PENDING`/`FULFILLED`/`FAILED`; all or nothing. `from` is the status the client showed: if the line has changed since, 409 names who changed it. See the rules below |
| POST | `/api/v1/transactions/{id}/lines/{lineId}/deliver` | `transactions:serve`. `{quantity}`: records that many more were handed over (never more than is left). The line becomes FULFILLED when all are |
| POST | `/api/v1/transactions/{id}/lines/{lineId}/short` | `transactions:serve`. `{reason}`: asks to close the undelivered rest as short. With `transactions:settle` it takes effect at once; otherwise it waits in the cashier's queue |
| DELETE | `/api/v1/transactions/{id}/lines/{lineId}/short` | `transactions:serve`. Withdraws an open request (its author, or a cashier) |
| POST | `/api/v1/transactions/{id}/lines/{lineId}/settle` | `transactions:settle`. `{decision: approve\|reject, note?}`; a note is required to reject. Approving closes the line and credits the customer |
| GET | `/api/v1/customers/{id}/credit?after=&limit=` | `customers:read`. `{balance, entries}`: the credit ledger, newest first |
| POST | `/api/v1/customers/{id}/credit` | `customers:credit`. `{amount, reason}`: a manual correction (positive adds, negative takes back; never below zero) |
| POST | `/api/v1/transactions/{id}/deprecate` | `transactions:deprecate`. `{reason}`. Logical delete: hidden from lists and reports, never removed |
| GET | `/api/v1/audit?entity=&entityId=&actorId=&action=&start=&end=&after=&limit=` | `audit:read`. Newest first. `entity` is `transaction`, `customer`, `item`, `user`, `role` or `org`; dates are org-timezone days. Each entry has a readable `summary` and `changes: [{field, before, after}]` (bookkeeping fields left out; embedded customers and line items shown by name) |
| POST | `/api/v1/me/password` | Any org user. `{currentPassword, newPassword}`; signs out your other sessions. Rate limited |
| GET / PATCH | `/api/v1/org` | `org:read` / `org:update`. `{name?, currency?, timezone?}`. Changing the currency converts nothing |
| POST | `/api/v1/org/transfer-ownership` | Owner only. `{newOwnerId, password}`. Rate limited |
| GET | `/api/v1/users` | `users:read`. Sorted by name, each with `isOwner` |
| POST | `/api/v1/users` | `users:manage`. `{displayName, email, password, roleIds}`; emails are unique across the platform (409) |
| PATCH | `/api/v1/users/{id}` | `users:manage`. `{displayName?, roleIds?, disabled?}`. See the rules above |
| DELETE | `/api/v1/users/{id}` | `users:manage`. Disables the user |
| POST | `/api/v1/users/{id}/password` | `users:manage`. `{password}`; signs the user out everywhere |
| GET | `/api/v1/roles` | `users:read` or `roles:manage`. System roles first, each with `userCount` |
| POST / PATCH / DELETE | `/api/v1/roles[/{id}]` | `roles:manage`. `{name, description, permissions}`; names are unique ignoring case |
| GET | `/api/v1/platform/orgs?search=&status=&after=&limit=` | Platform admins. Newest first, with owner and user count |
| PATCH | `/api/v1/platform/orgs/{id}` | Platform admins. `{status: "active" \| "suspended"}` |
| GET | `/api/v1/platform/orgs/{id}/users` | Platform admins. To pick a new owner |
| POST | `/api/v1/platform/orgs/{id}/transfer-ownership` | Platform admins. `{newOwnerId}`; recovery when the owner lost access |
| GET | `/api/v1/reports/daily?date=&groupBy=&format=` | `reports:read`. One day (default today in the org's timezone). `groupBy=item` (default), `group` or `tags`; `format=json` (default) or `xlsx`. Each currency has `payments` (what was paid by each method, with customer credit and unrecorded payments when there are any; they add up to the total) and every row has `paidWith`, the same split for that row |
| GET | `/api/v1/reports/range?startDate=&endDate=&groupBy=&format=` | `reports:read`. Same for a range of up to 366 days, both dates inclusive |
| GET | `/api/v1/dashboard/summary?range=7d\|30d&groupBy=` | `dashboard:read`. Totals per currency for the last 7 or 30 days (including today), the period before for comparison, the payment split, a breakdown by item, group or tag, and `pendingOrders` |
| GET | `/api/v1/dashboard/chart?range=7d\|30d` | `dashboard:read`. Sales per day, one series per currency, with zeros for days without sales |

Every create, update, deprecate and delete writes an `audit_logs` entry (with
before/after documents and the actor's name) in the same database transaction
as the change. Another org's ids behave exactly like missing ones (404).

Reports:

- **Days and totals:** a day runs from midnight to midnight in the org's
  timezone, so a DST day is 23 or 25 hours long. Deprecated transactions are
  always left out.
- **Status columns:** "Total" counts every line, whatever its status. The
  Fulfilled, Pending and Failed columns split that total, so failed items stay
  visible rather than silently disappearing.
- **Currencies:** every figure belongs to one currency, and amounts in
  different currencies are never added together. A range spanning a currency
  change shows one block per currency, with the org's current currency first.
- **Tags:** with `groupBy=tags`, a line counts under each of its tags (untagged
  lines under "Untagged"), so the tag rows can add up to more than the total.
- **Items:** with `groupBy=item`, rows are keyed by item id and named as the item
  was most recently sold in the period, so a renamed item stays one row.
- **Payments:** the method is recorded per order and covers what the customer
  paid; credit used is shown separately, so *Cash + UPI + Customer credit* equals
  the total sold. To break payments down by group, tag or item, the credit used on
  an order is split across its lines in proportion to their value (largest
  remainder, so the shares add up exactly) and stored on each line when the order
  is saved; the rest of a line counts under the order's method. Sales recorded
  before payment methods show as *Not recorded*.
- **Workbook layout:**
  - The **Summary** sheet has one block per currency: how customers paid, then a
    row per group (or tag, or item) with fulfillment and payment columns, then an
    overall row.
  - The **Payments** sheet lists every order with how it was paid (total, credit
    used, paid, method), then a total per currency: the sheet to reconcile the
    cash drawer and the UPI statement against.
  - With two or more groups (or tags), each gets its own sheet listing its line
    items: time in the org's timezone, transaction, customer, item, quantity,
    unit price, line total, credit used, paid by, currency, status, who set the
    status, and who recorded the sale. Each sheet ends with a total row per currency.
  - With fewer groups, or a breakdown by item, those lines are listed on the
    Summary sheet instead.

Fulfillment rules:

- Moving a line out of PENDING is a routine step. As the spec asks, it is
  recorded only in the line's `updatedAt`/`updatedBy`, not in the audit log.
- Changing a line that is already FULFILLED or FAILED is a correction. It needs
  `transactions:edit`, except that anyone may change their own step within
  2 minutes (a mis-tap at the counter).
- Corrections are audited ("fulfillment corrected: Espresso FULFILLED → FAILED"),
  except an own undo back to PENDING within those 2 minutes.
- Deprecated transactions can't be changed (409).

Delivery and credit rules:

- **A paid total never changes.** Whatever is not delivered is not taken off the
  order; it comes back to the customer as **credit**. Editing can only add to an
  order.
- The person serving (the **Server** role, `transactions:serve`) records what was
  delivered, in as many steps as needed, on the Serving page. If the rest of a line
  can't be delivered they ask for it to be closed as short, with a reason. They
  can't change prices, items or amounts, and can't issue credit.
- A cashier (`transactions:settle`) approves or rejects each request on the Billing
  screen.
  Approving closes the line (FULFILLED if anything was delivered, otherwise FAILED)
  and writes the undelivered value, at the price when sold, to the customer's credit
  ledger. A cashier closing a line themselves skips the request. Rejecting returns
  the line to the person serving with a reason. Closing a line as short is final.
- Credit is a ledger per customer (`credit_entries`), written in the same database
  transaction as whatever caused it, so a balance always equals the sum of its
  entries. It is in the org currency, never goes below zero and does not expire.
  Billing applies it automatically to the customer's next sale unless
  unticked; the sale then shows subtotal, credit used and amount to pay.
- Every sale records how the customer paid what credit didn't cover: Billing
  completes a sale with a **Cash** or **UPI** button (Ctrl/⌘+Enter for cash, with
  Shift for UPI), so the method is always chosen, never a default. A sale paid
  entirely with credit needs no method. Only `transactions:edit` can correct a
  method afterwards, and the change is audited.
- Removing (deprecating) a sale gives back any credit paid into it, and takes
  back the credit it issued, unless the customer has already spent that.
- Reports: *Total sales* is what was sold. For each line, *fulfilled* counts what
  was delivered, *pending* what is still to deliver and *failed* what was closed
  as short and credited.
- After pulling an update, run `make upgrade` (or `cd server && go run ./cmd/pamsctl upgrade`)
  once. It brings every org's system roles up to date (new roles, permissions and
  descriptions) and fills in derived fields on existing data, such as each line's
  share of the credit used on its order. It is safe to run again.

The Billing screen (`/counter`) shows a pending queue that refreshes every
15 s (polling, not change streams). It has one-tap fulfilled and can't-deliver buttons (the latter asks why, then closes the rest as short); fulfilled has Undo; the transaction
drawer offers the same actions plus corrections. The queue shows today's orders
by default, or the last 7 days or every date; the choice is remembered on that
device. When it leaves out older pending orders, it says how many there are,
with a "Show all" link. The Transactions list, the dashboard's pending count and
reports always cover every date.
