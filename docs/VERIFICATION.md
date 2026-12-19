# Verification log

## 27 October 2026: Razorpay refunds, prerendering, CSS budget

Checks run in a Linux workspace with Go 1.26.5, Node 22, PostgreSQL 16 and the project's locked
frontend dependencies (plus the two new SSR packages). Razorpay's API was replaced by a local test
double; no real money or real Razorpay account was involved.

| Check | Result |
|---|---|
| Baseline before changes: `go test ./...` with `TEST_DATABASE_URL`, `ng build` | Passed; build showed the known app.css warning (118 bytes over budget) |
| `gofmt`, `go vet ./...` | Clean |
| Handler tests (fake store) | Passed: 31 (6 new: refund accepted, refused by Razorpay, unknown outcome left for the webhook, rules and access, refund webhooks incl. `"notes": []`, gateway timeout) |
| PostgreSQL integration tests, `-race` | Passed: 28 (5 new: partial then full refund, failed refund frees the amount, webhooks never go backwards, webhook matches unanswered and dashboard refunds, only Razorpay-paid orders, 8 concurrent refunds never exceed the total) |
| Database upgrade | A database created by the previous API version (migrations 001 + 002, with an order) upgraded to 003 on restart |
| Live API: refunds | Over-refund → 409; Razorpay refusal → 502 and stored as failed; signed `refund.processed` webhook for a dashboard refund recorded once, repeat → "duplicate" |
| Browser (Admin → Orders → Refund…) | Two-step confirm, refund processed, status/notes/history update, staff-only view of failed attempts; desktop and phone width |
| `ng build` | Passed with no warnings: app.css now under budget (admin styles moved to admin.page.css); initial bundle 458 kB (was 467 kB: cart, account and admin load on demand) |
| Prerendering | 8 pages: home, services, 6 product pages, each with its own title, description, canonical URL and JSON-LD in the HTML. With the API down the build still passes (2 pages, no demo products in the HTML) |
| Browser on the production build (static host with `index.csr.html` fallback) | Prerendered pages hydrate with no errors; cart, account, admin and unknown products use the browser-only shell; a price changed after the build shows the live price; add to cart, pay-later checkout, service request, client-side navigation and admin status changes all work |
| Dev server (`pnpm start`) | Works as before (browser-only rendering in development); same shopper and admin checks pass |

Found and fixed during testing: with the server entry also active in the development configuration,
admin screens stopped refreshing after server replies under `ng serve`. The development
configuration now builds without the server entry; production builds prerender.

Not verified: real Razorpay test keys and webhooks (need your account and a public URL), the build on
your Windows PC (run `pnpm install`, then `pnpm build` with the API running), Google sign-in.

## 23 October 2026 (second session): run the project, then build the open tasks

Checks run in a Linux workspace with Go 1.26.5, Node 24.15, PostgreSQL 16 and the project's
locked frontend dependencies.

### Existing project, before any change

| Check | Result |
|---|---|
| `go vet ./...`, `go test ./...` | Passed |
| 17 PostgreSQL integration tests (`TEST_DATABASE_URL`) | Passed |
| API start against PostgreSQL | Passed (`/healthz` ok, catalogue served) |
| Angular `ng build` | Passed (warning: app.css 118 bytes over the 32 kB budget) |
| Browser: home, add to cart, checkout, service request, admin | Order and ticket created, but **pages did not refresh after server replies** (service confirmation missing, admin stuck on "Loading orders…"): the app is zoneless. Fixed. |

### After building the open tasks

| Check | Result |
|---|---|
| `gofmt`, `go vet ./...` | Clean |
| Handler tests (fake store) | Passed: 24 tests (11 new: cart privacy, customer linking, idempotency, TTL settings, history needs Google, Razorpay checkout/verify/gateway failure/webhook, photo URL validation, product detail and sitemap) |
| PostgreSQL integration tests, `-race` | Passed: 23 tests (6 new: versioned migrations incl. legacy upgrade, idempotency incl. 10 concurrent submits, reservation expiry, gateway payment recording, customer history, product photos) |
| Existing database upgrade | Passed: the database from the first run (with an order in it) upgraded to migrations 001 + 002 on restart |
| Angular `ng build` | Passed (same pre-existing app.css warning) |
| Browser walkthrough (Playwright, Razorpay API and Checkout replaced by local test doubles) | 16/16 passed: product photo on card; product page URL, title, canonical and Product JSON-LD; cart survives reload; closing Razorpay keeps the order reserved with "Pay now"; payment verified (amount sent in paise); double click creates one order; pay-later confirmation; service request confirmation; admin orders load and show the Razorpay payment; admin photo field; account page asks guests to sign in |
| Live API: signed webhook | Payment recorded; repeated event id skipped; bad signature 401 |
| Live API: customer history | Returns only the signed-in customer's orders and tickets |

Not verified: real Razorpay keys and webhooks (need your Razorpay account and a public URL), Google
sign-in with a real client ID, and the Windows machine itself (PostgreSQL is still not installed there).

## 23 October 2026: pending-task implementation

Checks run in a Linux workspace with Go 1.26.5 and PostgreSQL 16 (the project targets PostgreSQL 18;
nothing in the schema is version specific).

| Check | Result |
|---|---|
| `go vet ./...` | Passed |
| `go test ./...` (handler tests, fake store) | Passed: 13 tests |
| `go test ./... -race` with `TEST_DATABASE_URL` (real PostgreSQL) | Passed: 17 integration tests |
| Live API smoke test against PostgreSQL | Passed (details below) |
| Angular `pnpm build` | Not run in the workspace (npm registry not reachable there). Run on the project machine; see the pending-tasks file. |
| Google sign-in with a real client ID | Not performed: needs a Google OAuth Web Client ID |
| Browser end-to-end flows | Not performed |

Integration tests cover: seed never overwrites stock/prices on restart; seeding without demo
products; empty lists returned as `[]`; stock reservation and price/name snapshots; whole-basket
rollback when one line is short; repeated product lines counted together; unknown/inactive
products; 25 concurrent checkouts against stock 5 (exactly 5 succeed, no deadlock); cancellation
returns stock exactly once (including 10 concurrent cancels); fulfilment cancel cancels the order;
completed/delivered orders cannot be cancelled; payment transition rules; product create/update no
longer upsert; cart quantities; Google/local login roles and server logout; service ticket lifecycle.

Live smoke test (API binary + PostgreSQL, `ADMIN_TOKEN` set):

1. Admin orders without a token → 401.
2. Order of 2 × Student Performance Laptop → 201; product list stock 8 → 6.
3. Order of 99 units → 409 with a stock message.
4. Status `lost` → 400 listing allowed values.
5. Cancel → stock back to 8; reopening the cancelled order → 409.
6. Service request → 201; local login → 201 with role `customer`.
7. CORS preflight from `http://localhost:4200` allowed.
8. Camera order (stock 5 → 4), API restarted → stock still 4 (previously reset to 5 by the seed).
9. Graceful shutdown logged on stop.

## 20 October 2026: documentation review

| Check | Result |
|---|---|
| Read current Angular and Go source | Completed |
| Source navigation links in SOURCE_CODE_MAP.md | Passed |
| Backend `go test ./...` | Passed (four fake-store handler tests at that time) |
| Angular `pnpm build` | Bundle generated (420.18 kB initial); clean command exit not confirmed |
| Live PostgreSQL, Google login, browser flows, deployed SEO | Not performed |
