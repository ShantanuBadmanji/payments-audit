# Payments Audit Management System (PAMS) – Product Requirements Document

## Overview  
A **Payments Audit Management System (PAMS)** is a multi-tenant web application for small businesses (cafés, kiosks, food outlets, etc.) to record and audit point-of-sale transactions without processing actual payments. It is *record-only* (no payment gateway). Users log payments against customers and items. Key features include per-organization data isolation, customer and inventory management, transaction entry/editing, delivery/fulfillment status per item, and reporting (daily audits, custom date ranges, exports, dashboards). The system must be simple for busy counter staff (minimal typing, quick entry via dropdowns), yet provide full reporting for accounting/audit purposes.

### Goals  
- **Audit Trail**: Fully record each transaction (customer, items, quantities, totals, user, timestamps) with **no hard-deletion** – only logical removal flags. All changes are auditable.  
- **Multi-Tenant**: Each Organization (Org) has isolated data (shared schema, separate records) with its own currency and timezone settings. Multiple users (roles) per Org.  
- **Fast Counter Entry**: A minimal, efficient counter interface for quick transaction entry. Customers and items searchable, quantities select via dropdown, no free-text entry on counter screen.  
- **Customer & Inventory Management**: CRUD for customers and catalog items. Customers can have *associations* (e.g. family members), to aid searching/selection. Items have groups and tags for categorization.  
- **Reporting & Dashboard**: Generate daily and custom-range reports (tables, XLSX workbook export) grouped by item groups/tags, with summary sheets. Provide charts/dashboards for key metrics.  
- **Design**: A clean, simple light-themed UI with defined design tokens (colors, typography, spacing) for consistency and ease of theming.

### Non-Goals  
- No actual payment processing or gateway integration – PAMS only records that payment occurred.  
- No multi-currency arithmetic: Even if Org changes currency or multiple currencies appear in data, do **not** sum across different currencies. Show breakdown by currency if needed.  
- No dark theme initially (light theme only).  
- No extensive fulfillment logs: we track only current status per line item, with `updatedAt/updatedBy`.

## Key Roles & Permissions  
- **Org Admin**: Manages Org settings (currency, timezone), users, and can do all actions (CRUD on customers, items, transactions, view reports).  
- **Manager/Accountant**: Can manage customers/items, view/add/edit transactions, run reports/dashboard.  
- **Cashier/Counter Staff**: Can search/create customers, enter new transactions, mark fulfillment. Limited to transactions and viewing limited data (no user or org config).  
- **Read-Only Auditor (optional)**: Can view all data and reports but not modify.

_All data and actions are scoped by `orgId`. Users authenticate and are always tied to an Org._  

## Data Models & Schemas  

### Organization (`orgs` collection)  
Represents each tenant/business.  
**Fields:**  
- `_id` (ObjectId) – auto-generated.  
- `name` (string) – organization name.  
- `currency` (string) – ISO currency code, e.g. `"USD"`. (Org-wide default currency.)  
- `timezone` (string) – IANA timezone identifier, e.g. `"Asia/Kolkata"`. Used for date grouping.  
- *(Optional: other org-level settings.)*

**Indexes:**  
- `_id` is unique.  
- `name` unique if needed.  

### User (`users` collection)  
Each user belongs to one Org.  
**Fields:**  
- `_id` (ObjectId).  
- `orgId` (ObjectId) – references `orgs._id`.  
- `email` (string) – login identifier (unique per org).  
- `passwordHash` (string) – securely hashed (bcrypt/argon).  
- `displayName` (string).  
- `role` (enum) – e.g. `ADMIN`, `MANAGER`, `CASHIER`.  
- `createdAt`, `updatedAt` (timestamps).  

**Indexes:**  
- Unique compound index on `(orgId, email)`.  

### Customer (`customers` collection)  
Represents a customer/recipient (payer). Unique per Org.  
**Fields:**  
- `_id` (ObjectId).  
- `orgId` (ObjectId).  
- `displayName` (string) – full name.  
- `slug` (string) – **kebab-case**, lowercase, derived from `displayName` (e.g. `"john-doe"`). **Mutable**, but must remain unique per org (used for search friendly ID).  
- `associations` (array of sub-documents) – related customers (family, references).  
  - Each element: `{ _id: ObjectId, orgId: ObjectId, displayName: string, slug: string }` – this is a *snapshot* of the associated customer. This list is expected to be small (e.g. ≤5).  
- `tags` (array of string) – optional (not required; could use to categorize customers if needed).  
- `createdAt`, `updatedAt`, `createdBy`, `updatedBy` – audit fields (userId references).  

**Indexes:**  
- Unique on `(orgId, slug)`.  
- Text index on `(displayName, slug)` to support search (or use regex on slug).  

**Notes:** Slug is not the primary identity – it's a URL-friendly version of the name to facilitate search without joins. _Example document:_  
```jsonc
{
  "_id": ObjectId("..."),
  "orgId": ObjectId("..."),
  "displayName": "Alice Smith",
  "slug": "alice-smith",
  "associations": [
    { "_id": ObjectId("..."), "orgId": ObjectId("..."), "displayName": "Bob Smith", "slug": "bob-smith" }
  ],
  "tags": ["vip"],
  "createdAt": ISODate("2026-01-01T10:00:00Z"),
  "createdBy": ObjectId("..."),
  "updatedAt": ISODate("2026-02-01T12:00:00Z"),
  "updatedBy": ObjectId("...")
}
```

### Inventory Item (`items` collection)  
Products or services offered. Each belongs to an Org.  
**Fields:**  
- `_id` (ObjectId).  
- `orgId` (ObjectId).  
- `name` (string) – item name.  
- `slug` (string) – kebab-case version of name (mutable, unique per org).  
- `price` (integer) – in smallest currency unit (e.g. cents) as integer, to avoid floating errors.  
- `group` (string) – category of item (e.g. `"coffee"`, `"sandwiches"`). **Normalized:** lowercase kebab-case.  
- `tags` (array of string) – tags/keywords (e.g. `"breakfast"`, `"cold-drinks"`), **normalized** to lowercase kebab-case.  
- `createdAt`, `createdBy`, `updatedAt`, `updatedBy`.  

**Indexes:**  
- Unique on `(orgId, slug)`.  
- Index on `orgId` and possibly on `group` for grouping queries.  
- Text index on `name` if needed for search.  

_Example document:_  
```jsonc
{
  "_id": ObjectId("..."),
  "orgId": ObjectId("..."),
  "name": "Espresso",
  "slug": "espresso",
  "price": 300,  // e.g. $3.00
  "group": "coffee",
  "tags": ["hot", "caffeinated"],
  "createdAt": ISODate("2026-01-05T08:00:00Z"),
  "createdBy": ObjectId("..."),
  "updatedAt": ISODate("2026-01-07T09:30:00Z"),
  "updatedBy": ObjectId("...")
}
```

### Transaction (`transactions` collection)  
A recorded sale/order (audit record).  
**Fields:**  
- `_id` (ObjectId).  
- `orgId` (ObjectId).  
- `customer` (sub-document or ref): `{ _id: ObjectId, displayName: string, slug: string }` – snapshot of the customer at time of transaction. (We also store `customerId: ObjectId` if needed.)  
- `lineItems` (array of sub-documents) – each item purchased.  
- `currency` (string) – ISO code, copied from Org at creation time (in case Org currency later changes).  
- `total` (integer) – sum of (quantity * price) in smallest unit, for each line (only for this currency).  
- `deprecated` (boolean) – flag for logical deletion (default `false`). No actual deletion.  
- `createdAt`, `createdBy` (userId), `updatedAt`, `updatedBy`.  

Each `lineItem` sub-document:  
```jsonc
{
  "itemId": ObjectId, 
  "name": string, 
  "price": integer, 
  "group": string, 
  "tags": [string],
  "quantity": number, 
  "fulfillmentStatus": string, 
  "updatedAt": Date, 
  "updatedBy": ObjectId 
}
```
- `itemId`: references `items._id`.  
- `name`, `price`, `group`, `tags`: **immutable snapshots** of the item data at time of sale. This ensures historical accuracy even if item record changes.  
- `quantity`: integer (>=1).  
- `fulfillmentStatus`: one of `["PENDING", "FULFILLED", "FAILED"]`. Initially `PENDING`. Updated when order is fulfilled or marked unable to fulfill.  
- `updatedAt`, `updatedBy`: timestamp/user of last status update (and any edits to this line).  

**Example transaction doc:**  
```jsonc
{
  "_id": ObjectId("..."),
  "orgId": ObjectId("..."),
  "customer": { "_id": ObjectId("..."), "displayName": "Alice Smith", "slug": "alice-smith" },
  "lineItems": [
    {
      "itemId": ObjectId("..."),
      "name": "Espresso",
      "price": 300,
      "group": "coffee",
      "tags": ["hot", "caffeinated"],
      "quantity": 2,
      "fulfillmentStatus": "FULFILLED",
      "updatedAt": ISODate("2026-02-10T12:15:00Z"),
      "updatedBy": ObjectId("..."),
    }
  ],
  "currency": "USD",
  "total": 600,
  "deprecated": false,
  "createdAt": ISODate("2026-02-10T12:00:00Z"),
  "createdBy": ObjectId("..."),
  "updatedAt": ISODate("2026-02-10T12:15:00Z"),
  "updatedBy": ObjectId("...")
}
```

**Indexes:**  
- Index on `(orgId, createdAt)` to support date range queries.  
- Possibly on `(orgId, deprecated)` to filter out deleted.  
- Possibly on `customer.slug` or `customer._id` if searching by customer.  

### Data Relationships  
- **Org Isolation:** All collections include `orgId`. All queries in code must filter by current user’s `orgId` (tenancy enforcement).  
- **Customers & Associations:** Associations are *embedded snapshots*, not separate join collection. This avoids complex joins (embedding related references is a common MongoDB pattern).  
- **Items & Transactions:** Transactions embed item snapshots; no separate join needed to display transaction lines.  
- **Users:** `createdBy/updatedBy` store userId; to display user names, fetch on demand or store a displayName snapshot as needed.  

## Backend Architecture (Go)  
- **Framework:** Use Go (latest stable version) with a web framework or router (e.g. [Chi](https://go-chi.io/) or [Gin](https://gin-gonic.com/)). Modularize by packages (`models`, `db`, `handlers`, `auth`, etc.).  
- **API Style:** RESTful JSON API. All endpoints under `/api/v1/` or similar.  
- **Database:** MongoDB Atlas via official [Go driver](https://pkg.go.dev/go.mongodb.org/mongo-driver). Use a single cluster/database with collections as above. **Do not** use MongoDB multi-tenancy features – enforce via `orgId` in each query.  
- **Authentication & Sessions:** Use JWT tokens. Upon login, issue an HTTP-only cookie or Bearer token with JWT (containing `userId`, `orgId`, `role`). Protect routes by verifying JWT. Store a secure secret (`JWT_SECRET`) in env. JWT expiry ~1h and use refresh tokens (long-lived or re-login) for security. Encrypt passwords with bcrypt.  
- **Authorization:** Middleware to check user role for protected actions (e.g. only Admin/Manager can add items).  
- **Validation:** Use Go struct tags and validation library (e.g. [go-playground/validator](https://pkg.go.dev/github.com/go-playground/validator)). Validate request bodies (required fields, string patterns, number ranges). Return HTTP 400 with error messages on invalid input.  
- **Error Handling:** Consistent JSON error responses (e.g. `{"error": "Description"}`). Use 4xx for client errors, 5xx for server. Log errors server-side.  

### Packages and Structure  
- `server/` – app entry, router setup, middleware (auth, logging, recovery).  
- `pkg/models/` – Go structs matching data models, with JSON/BSON annotations.  
- `pkg/db/` – Mongo connection and helper functions (get collections, create indexes on startup).  
- `pkg/handlers/` – HTTP handlers for each resource (customers, items, transactions, reports).  
- `pkg/auth/` – JWT generation/verification, password hashing.  
- `pkg/analytics/` (optional) – logic for report generation (grouping, totals, charts data).  
- `pkg/utils/` – shared utilities (timezone handling, currency formatting).  

### REST API Endpoints  

#### Auth & Org Settings  
- `POST /api/v1/login` – credentials (email/password). Returns JWT.  
- `POST /api/v1/logout` – invalidate session/jwt (if storing tokens).  
- `GET /api/v1/org` – get org settings (currency, timezone).  
- `PATCH /api/v1/org` – update org settings (Admin only).  

#### Users (Admin only)  
- `POST /api/v1/users` – create user.  
- `GET /api/v1/users` – list users of org.  
- `PATCH /api/v1/users/{id}` – update (e.g. role).  
- `DELETE /api/v1/users/{id}` – remove user.  

(Alternatively, skip user endpoints if managed externally; but we'll include basics.)

#### Customers  
- `POST /api/v1/customers` – create new customer. Body: `{displayName, associations:[...], tags:[...]}`. Generate `slug` from name.  
- `GET /api/v1/customers?search=alice` – list/search customers by name/slug. Use text search or case-insensitive partial match.  
- `GET /api/v1/customers/{id}` – detail (including associations).  
- `PATCH /api/v1/customers/{id}` – update name, associations, tags. Recompute slug if name changes; ensure new slug uniqueness (handle rename).  
- *Association management:* Since associations are embedded, updating associations simply edits the array. We may provide an endpoint to add/remove association by customer ID.  
- `DELETE /api/v1/customers/{id}` – logical removal (or block) if needed (set an `archived` flag). Out of scope for now (not in requirements).  

#### Items (Inventory)  
- `POST /api/v1/items` – add item. `{name, price, group, tags}`. Normalize strings to kebab-case.  
- `GET /api/v1/items` – list all items or search (by name or group).  
- `GET /api/v1/items/{id}` – detail.  
- `PATCH /api/v1/items/{id}` – update fields.  
- `DELETE /api/v1/items/{id}` – remove item (we can allow deletion since no archive requirement).  

#### Transactions  
- `POST /api/v1/transactions` – create new transaction. Body: includes `customerId`, array of `{itemId, quantity}`, etc. Server looks up item details to fill snapshot and calculate total. Sets `currency` from org. Returns created transaction.  
- `GET /api/v1/transactions?start=YYYY-MM-DD&end=YYYY-MM-DD` – list transactions in date range (filter by createdAt, include `deprecated=false`). Support pagination if needed.  
- `GET /api/v1/transactions/{id}` – view details (including items and fulfillment status).  
- `PATCH /api/v1/transactions/{id}` – update an existing transaction (e.g. to mark deprecated or adjust items). Only allow editing by Admin/Manager; Cashiers normally shouldn’t edit past transactions. Track audit: update `updatedAt/updatedBy`.  
- **Fulfillment:** To update `fulfillmentStatus` on a line, use the same PATCH. Example: body `{ lineItems: [{ index: 0, fulfillmentStatus: "FULFILLED" }] }`. Server updates `lineItems[0].updatedAt/updatedBy`. (Alternatively, a dedicated endpoint for fulfillment updates.)  
- **Logical Delete:** A transaction is “removed” by `PATCH ... {deprecated:true}`. Filter it out in listings.

#### Reports & Dashboard  
- **Daily Audit Report (XLSX):**  
  - `GET /api/v1/reports/daily?date=YYYY-MM-DD` – generates an Excel workbook for that date. Group transactions by `group` or tags. Workbook rules: 
    - **Summary sheet:** total count and revenue by group. 
    - **Group sheets:** If ≥2 distinct groups exist, create one sheet per group listing transactions for that group (columns: time, customer, items, qty, total, status).  
    - Only include transactions where `createdAt` falls in Org’s date range (midnight-to-midnight in Org timezone).  
    - If multiple currencies present, only aggregate same-currency rows together (see Currency policy).  
  - Use [SheetJS (xlsx)](https://docs.sheetjs.com/) or similar to generate multi-sheet Excel.  
- **Custom Date Range Report (XLSX):** Similar to daily, but for arbitrary start/end dates.  
  - Query params `startDate`, `endDate`, optional grouping parameter (e.g. `?groupBy=tags`).  
- **Dashboard Data (JSON):**  
  - `GET /api/v1/dashboard/summary` – returns aggregated metrics (total sales, transaction count) for past week/month, breakdown by group/tag, etc.  
  - `GET /api/v1/dashboard/chart?range=7d` – returns time-series data (e.g. totals per day) for last 7 or 30 days.  

The frontend uses these to render charts.

## Change Streams Guidance  
If using MongoDB change streams (e.g. to push real-time updates), scope them narrowly. We expect high rate of inserts (new transactions), which need not trigger UI updates beyond reloading data on save. We may open streams on `transactions` collection filtering on `operationType: ["update", "delete"]` to capture fulfillment updates or deletions (which are rarer). However, default implementation can be polling or fetching fresh reports on demand. 

## Data and Normalization Rules  
- **Case Normalization:** All `slug`, `group`, `tags` fields must be stored in lowercase kebab-case (e.g. `"to-go-box"`). On input, sanitize strings by trimming, lowercasing, replacing spaces/special chars with hyphens. This ensures consistency and easy searching (no unexpected casing).  
- **Unique Constraints:**  
  - `(orgId, customer.slug)` unique.  
  - `(orgId, item.slug)` unique.  
  - `(orgId, user.email)` unique.  
  - We rely on these for lookups rather than joins (embedding references).  
- **Timestamps:** Store all times in UTC (`createdAt`, `updatedAt`). For queries by date, convert or interpret in Org’s timezone at application layer.  
- **Currency:** Store currency code on each transaction. If Org’s currency changes, old transactions keep their original currency code.

## Frontend Architecture  

- **Framework:** React (with TypeScript) and Vite for build/bundling. State management via Context or a lightweight store. UI components in a modular structure (by page or feature).  
- **Routing:** React Router (v6) for client-side navigation. Paths by role: `/login`, `/dashboard`, `/customers`, `/items`, `/transactions`, `/counter`, `/reports`, etc.  
- **Design & Styling:** Use CSS variables (design tokens) and a light theme. Optionally a UI component library (e.g. [Chakra UI](https://chakra-ui.com/) or [Mantine](https://mantine.dev/)) for rapid development, styled to our tokens; or build custom simple components.  
- **Responsive:** Mobile-first design; counter page and reports should work on tablets and desktops. Ensure elements are accessible (ARIA labels, focus outlines, keyboard nav).  
- **Key Pages/Components:**  
  - **Login Page:** email/password fields, login button. Basic validation (non-empty).  
  - **Dashboard:** Overview metrics, charts (line chart of revenue over time, pie/bar of sales by group). Show only if user has access.  
  - **Customers:** List with search input. Table of customers (Name, tags, actions). “Add Customer” form (modal or separate page) to enter name, associations (autocomplete to existing customers), tags. On search, suggestion dropdown shows results with “Name (assoc of X)” hint for associated customers. *For example: `Alice (assoc of Bob)` if Alice is linked to Bob.*  
  - **Items:** List and “Add Item” form (name, price, group, tags). Group and tags inputs could be free-text that normalizes.  
  - **Transaction Entry (Counter/POS):** 
    - **Customer selector**: at top, search box for customer by name. If none found, a quick “Add new customer” option creates it inline (just name needed). 
    - **Item entry**: search field or category list to pick items. Each selected item appears in a “cart” list with quantity selector. 
      - The **Quantity selector**: default 1. Up/down dropdown with 1–10 plus a numeric input if >10 (or vice versa) for quick selection. For example, a dropdown of [1–10] and an “+” to expand input. This minimizes typing for most common small orders, but allows large orders. 
    - **Fulfillment**: After saving, the transaction can be marked as `PENDING` by default. Later, a list view (or same screen) shows pending items with a “Fulfill” button. 
    - **Total**: Auto-calculated sum displayed. 
    - **Save Button**: finalizes the transaction.  
  - **Transactions List:** Filterable by date range, status (pending/fulfilled). Can edit (if not fulfilled) or mark deprecated. Clicking a transaction shows details and allows fulfillment updates.  
  - **Reports Page:** Inputs for selecting date range or “Today”. Options for grouping (by group or tags). “Generate” button produces table and charts. Also an “Export to Excel” button to download workbook.  
  - **Organization Settings:** Form to view/edit Org name, currency, timezone (only for Admin).  

- **Component / CSS Design Tokens:**  
  Define CSS variables (in `:root` or a theming file). Example tokens:  
  ```css
  :root {
    /* Colors */
    --color-primary: #2a9d8f;
    --color-secondary: #264653;
    --color-accent: #e76f51;
    --color-success: #4caf50;
    --color-error: #f44336;
    --color-bg: #ffffff;
    --color-surface: #f5f5f5;
    --color-text: #333333;
    /* Typography */
    --font-sans: 'Inter', sans-serif;
    --font-heading: 'Roboto Slab', serif;
    --text-base: 1rem;
    --text-lg: 1.125rem;
    --text-xl: 1.25rem;
    /* Spacing */
    --spacing-xs: 4px;
    --spacing-sm: 8px;
    --spacing-md: 16px;
    --spacing-lg: 24px;
    --spacing-xl: 32px;
    /* Border radius */
    --radius-sm: 4px;
    --radius-md: 8px;
    --radius-lg: 16px;
    /* Shadows */
    --shadow-sm: 0 1px 3px rgba(0,0,0,0.1);
    --shadow-md: 0 4px 6px rgba(0,0,0,0.1);
  }
  ```
  Components (buttons, inputs, cards, etc.) use these tokens. E.g., primary buttons use `var(--color-primary)` background, white text; error messages use `var(--color-error)`. Ensure high contrast for accessibility. Provide hover/focus states (e.g. darken primary color on hover). Use consistent spacing from tokens.  

- **Charts and Exports:**  
  - **Chart Library:** Use a React chart library, e.g. **Recharts** (popular, SVG-based, good for dashboards). It supports LineChart, BarChart, PieChart for our needs.  
  - **Export Library:** Use [SheetJS (xlsx)](https://github.com/SheetJS/sheetjs) to generate Excel files. It supports multiple sheets in a workbook. When “Export” is clicked, front-end calls the report API to get data and then uses SheetJS in the browser to build and download the `.xlsx` file with separate sheets per group (e.g. “Summary”, “Coffee”, “Sandwiches”).  

## Workflow/User Journeys  

1. **Org Setup:** Admin registers Org (name, initial currency, timezone) and creates Admin user.  
2. **Login:** User logs in; receives JWT; client stores token (HTTP-only cookie or memory).  
3. **Add Users:** Admin adds users with roles (optional first phase).  
4. **Manage Inventory:** User (Manager/Admin) defines items via “Add Item” (name, price, group, tags). Example: Espresso ($3), group “coffee”, tags [“hot”, “caffeinated”]. Groups and tags are auto-normalized to lower-case kebab-case.  
5. **Manage Customers:** User adds customers via “Add Customer”. Enter “Display Name”; slug auto-fills (editable). Can add association by selecting another existing customer. E.g. add “Bob Smith”, then later add Alice and mark Bob as an associate.  
6. **Enter Transaction (Counter):**  
   - Cashier selects customer: typing “ali” shows “Alice Smith” etc. Option to create if not found.  
   - Cashier adds items: typing shows suggestions or selecting category. For each item, pick quantity (default 1) from dropdown or quick number buttons. Item total and running total update.  
   - Cashier presses “Complete”. The record saves with `createdBy` = cashier, timestamp now, `fulfillmentStatus` default “PENDING”.  
7. **Fulfill Orders:** On a “Counter Dashboard” or “Transactions List” page, pending transactions are listed. Counter person taps “Mark Fulfilled” on each item (sets status and updatedBy/updatedAt).  
8. **Reporting/Audit:** At day’s end or on demand, user goes to Reports page, selects date (defaults to today) and grouping. System generates table and charts. User clicks “Export” to download `.xlsx` file. The workbook has a “Summary” sheet and one sheet per item group (if >1 group exists). Each sheet lists transactions. Totals are shown in Summary. If Org ever has multi-currency data (rare), each currency is handled separately: either produce separate sheets per currency or label currencies in totals. Summations never mix currencies.  
9. **History & Audit:** All changes (transaction creation, edits, deletions) are timestamped and user-attributed. An Admin can view an “Activity Log” (optional feature) to see who did what (type: create/update, on which record, details).  

## Testing Strategy  
- **Backend Tests:** Unit tests for service and handler logic using Go’s `testing` package. Mock Mongo where possible (or use a local test database). Test validation, authorization, and business rules (e.g. preventing negative qty).  
- **Frontend Tests:** Use Jest + React Testing Library for components (rendering, user events). End-to-end tests with Cypress or Playwright for key flows (login, create transaction, report export).  
- **Integration Tests:** Optional integration test suite hitting real API (e.g. using SuperTest or Postman/Newman).  
- **Linters/Formatters:** Enforce code style.  

## Deployment & Environment  
- **Configuration:** Environment variables for sensitive data: `MONGODB_URI`, `JWT_SECRET`, `APP_PORT`, etc.  
- **Hosting:** Deploy backend (Docker container or binary) to cloud (e.g. AWS/GCP/Azure) with connection to MongoDB Atlas. Frontend can be static hosted (Netlify/Vercel) or served by Go server.  
- **Building:** Use multi-stage Docker build: compile Go, then run. Frontend: build with Vite, include in container or separate.  
- **Logging:** Use structured logging (e.g. zap or logrus) for backend.  
- **Monitoring:** Not required in MVP, but consider basic error reporting.

## Acceptance Criteria  
1. **Auth & Permissions:**  
   - Users authenticate with email/password. JWT protects API.  
   - User roles enforced: e.g. Cashier cannot delete items.  
2. **Org-level Isolation:**  
   - A user sees only their Org’s data. A bug would be if data crosses Orgs.  
3. **Customer Management:**  
   - Can create customers with name and associations.  
   - Search by name/slug returns matching customers.  
   - Changing a customer’s name updates slug and maintains uniqueness (if collision, throw error).  
   - Associations: adding an association stores reference snapshot (no need for joins). UI shows “Name (assoc of OtherName)” format.  
4. **Item Management:**  
   - Create/edit/delete items with name, price, group, tags.  
   - Names case-insensitive uniqueness enforced via slug.  
5. **Transaction Entry:**  
   - Can start a transaction by selecting/creating a customer.  
   - Can add multiple items with quantities (1–10 dropdown, or manual input beyond). Total updates correctly.  
   - Saving a transaction creates record with correct snapshots, user and timestamps.  
   - Can edit a transaction (e.g. adjust qty or mark fulfilled). `updatedAt/updatedBy` fields change.  
   - **No actual deletion**: deleting a transaction is a logical flag. UI should filter out deprecated transactions by default.  
6. **Fulfillment Tracking:**  
   - Each line item starts as “PENDING”.  
   - Cashier can mark items “FULFILLED” or “FAILED” (out-of-stock/no-show).  
   - Item’s `updatedAt` and `updatedBy` reflect this change. (No separate activity log for fulfillment steps is stored beyond these fields).  
7. **Reporting:**  
   - Reports respect Org’s timezone: e.g. “daily” is midnight-to-midnight local time.  
   - Daily report endpoint returns correct transactions and group summaries.  
   - Workbook export generates one “Summary” sheet and group sheets (only if ≥2 distinct groups).  
   - Currency handling: if all in one currency, show totals in that currency. If multiple, break out by currency (e.g., separate columns or separate sheets). No cross-currency sums.  
8. **Dashboard/Charts:**  
   - Frontend displays total sales over time (line chart).  
   - Displays breakdown by group or tag (pie or bar). Charts update with new data correctly.  
9. **UX:**  
   - Counter interface allows entry with minimal clicks/taps. Quantity selector works as specified.  
   - Forms validate required fields; errors shown.  
   - Color scheme and styling use the defined tokens, and accessibility guidelines (contrast, labels) are met.  
10. **Security & Data:**  
   - Passwords are hashed, JWT secures sessions.  
   - API endpoints require authentication.  
   - MongoDB indexes exist so queries (search by name, get transactions by date) are efficient.  
   - Data migrations/seed: there should be initial seed script to create a default Org/user and some sample items (optional).  

## Implementation Plan (High-Level Phases)  

1. **Setup & Core:**  
   - Initialize repos, set up Go server and React project with Vite.  
   - Implement Org and User models, auth (login, JWT).  
   - Connect to MongoDB, create DB indexes. Test basic API connectivity.  

2. **Customers & Items:**  
   - Build Customer CRUD with slug/association logic. Frontend pages for list/add/edit.  
   - Build Item CRUD with normalization. Frontend list/add.  

3. **Transactions:**  
   - API for creating transactions (with item lookup and snapshot).  
   - Frontend Counter page: customer search/add, item search/add, qty selector, total calculation.  
   - Save transaction and display confirmation.  

4. **Fulfillment Updates:**  
   - Enable updating `fulfillmentStatus` via transaction edit.  
   - Update frontend to mark items fulfilled.  

5. **Reporting & Dashboard:**  
   - Backend report generation (aggregation pipeline for totals by group).  
   - Frontend report interface and charts using Recharts.  
   - Implement Excel export using SheetJS (multi-sheet as needed).  

6. **Polish & AuthZ:**  
   - Add user role checks, admin pages.  
   - Add styling, finalize design tokens and UI polish.  
   - Implement settings page (timezone, currency).  

7. **Testing & Deployment:**  
   - Write automated tests.  
   - Prepare deployment (Docker, env configs).  
   - Documentation and ready-to-run (scripts for seeding).  

Each phase has associated acceptance criteria from above. The goal is a “go-live” minimum viable PAMS by end of phase 5, with phase 6-7 ensuring robustness and reliability.

