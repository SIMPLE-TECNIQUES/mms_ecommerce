# MMS Electronics — Technical Documentation

**Source snapshot:** 20 October 2026  
**Workspace:** `F:\MMS\mms project`  
**Scope:** Current local source code for the electronics commerce and services platform.

This document describes what the code currently implements, how it works, and where to change it. “Implemented” means the source exists; it does not imply that the feature has been verified against a live database or deployed website. Historical planning notes and README files are secondary to the source inspected for this document.

## Contents

1. [Platform overview](#1-platform-overview)
2. [Architecture and technology](#2-architecture-and-technology)
3. [Feature catalogue](#3-feature-catalogue)
4. [Source code locations](#4-source-code-locations)
5. [Frontend code concepts](#5-frontend-code-concepts)
6. [Backend code concepts](#6-backend-code-concepts)
7. [Database design](#7-database-design)
8. [API reference](#8-api-reference)
9. [Business workflows](#9-business-workflows)
10. [Authentication and security](#10-authentication-and-security)
11. [SEO and GEO](#11-seo-and-geo)
12. [Setup and build](#12-setup-and-build)
13. [Tests and verification](#13-tests-and-verification)
14. [Known limitations and unfinished work](#14-known-limitations-and-unfinished-work)
15. [Maintenance guide](#15-maintenance-guide)

## 1. Platform overview

MMS Electronics combines an electronics catalogue with a service request desk. Customers can browse laptops, cameras, desktop PCs, printers and accessories; filter products; select products for checkout; submit an order request; and request device repairs, installation or support. Staff use an admin page to manage products, orders, payment records, fulfilment details and service tickets.

The current interface prioritizes services: the home page opens with an MMS Service Hub, and a dedicated service marketplace presents available support options and a request form.

There are three separate source folders:

| Folder | Purpose | Current role |
|---|---|---|
| `F:\MMS\mms project\storefront-angular` | Angular application | Main storefront and admin UI |
| `F:\MMS\mms project\backend-api` | Go HTTP API and PostgreSQL persistence | Main backend |
| `F:\MMS\mms project\ecommerce-display` | HTML/CSS/JavaScript display prototype | Earlier standalone prototype; not the Angular runtime |

MMS Computers is a standalone project in development. It has no registered public domain.

## 2. Architecture and technology

```mermaid
flowchart TD
    Browser[Customer or staff browser] --> Angular[Angular SPA: storefront and admin]
    Angular --> State[CommerceState and AuthService]
    State -->|HTTP JSON| API[Go net/http API]
    API --> Store[PostgresStore through Store interface]
    Store -->|pgx connection pool and SQL| DB[(PostgreSQL)]
    Angular --> Storage[localStorage and sessionStorage]
    State --> Fallback[Bundled product/category fallback]
    Angular --> GIS[Google Identity Services]
    API --> Google[Google ID token verifier]
```

The architecture is a browser-rendered single-page application plus a separate backend. The backend is one Go application with internal packages, not a collection of microservices. There is no ORM, Redux/NgRx store, server-side Angular rendering, or payment gateway SDK in the inspected source.

| Layer | Technology declared in project | Purpose |
|---|---|---|
| Frontend framework | Angular `^22.2.0` | Standalone components, templates, routing, dependency injection |
| Language | TypeScript `~6.0.2` | Typed frontend models and logic |
| Reactive APIs | Angular signals; RxJS `~7.8.0` | UI state, derived state, HTTP subscriptions and router events |
| Forms | `@angular/forms` | Template-driven forms using `ngModel` |
| HTTP client | `@angular/common/http` | JSON API requests |
| Styling | CSS | Responsive layout, CSS variables, grids, icons and animations |
| Frontend tooling | Angular CLI/build `^22.2.0`; pnpm `11.25.0` | Serve, bundle and build |
| Backend language | Go directive `1.26.5` in `go.mod` | API and database logic |
| HTTP server | Go standard library `net/http` | Method/path routing, middleware and JSON responses |
| Database driver | `github.com/jackc/pgx/v5 v5.7.6` | PostgreSQL queries, transactions and pooling |
| Google verification | `google.golang.org/api/idtoken` | Backend verification of Google credentials |
| Database | PostgreSQL; Compose image `postgres:18` | Relational persistence |
| Testing | Go `testing` and `net/http/httptest` | Existing isolated handler tests |

These are manifest declarations, not claims about the newest published versions. The frontend lockfile is `pnpm-lock.yaml`; backend dependency checksums are in `go.sum`.

## 3. Feature catalogue

### 3.1 Storefront and shopping

| Feature | Current behavior | Source |
|---|---|---|
| Responsive navigation | Home, Services, Cart and Admin links; mobile menu; cart count; profile menu | `app.ts`, `app.html`, `app.css` |
| Service-first home | Service hub and quick service cards before product browsing | `home.page.html` |
| Category browsing | Multi-select camera, laptop, PC, printer and accessory filters | `CommerceState.toggleCategory`, `filteredProducts`; `home.page.html` |
| Product search | Case-insensitive matching across product name, category, use case, description, specifications and attached services | `CommerceState.filteredProducts` |
| Budget filtering | Under ₹50,000; ₹50,000–₹1,00,000 inclusive; above ₹1,00,000 | `CommerceState.filteredProducts` |
| Service availability filter | Keeps products with at least one attached service | `CommerceState.filteredProducts` |
| Product presentation | Name, description, badge, use case, specifications, first service, integer INR price and stock | `home.page.html` |
| Stock display | In-stock count or out-of-stock label; prevents adding unselected zero-stock products | `home.page.html`, `cart.page.html` |
| API catalogue loading | Requests categories and products separately; starts with fallback data and replaces it on nonempty successful responses | `CommerceState.loadCatalogue` |
| Cart selection | Add/remove one selected instance of each product; derived count and sum | `CommerceState.selectedIds`, `selectedProducts`, `cartTotal` |
| Backend cart support | Creates a cart or attempts to reload a saved cart when adding; posts additions and deletes removals | `ensureBackendCart`, `createBackendCart`, `applyBackendCart` |
| Checkout request | Customer name, email and payment preference; posts selected products with quantity one | `cart.page.ts`, `cart.page.html`, `CommerceState.placeOrder` |
| Stock conflict message | HTTP 409 produces a specific insufficient-stock message | `CartPage.placeOrder` |

The header search field updates the product search signal, but its Search link navigates to `/services`. The services list itself does not consume this search signal. This is not yet a unified product-and-service search engine.

### 3.2 Service desk

The service catalogue is currently a static array in `commerce-state.service.ts`, with 18 options across five groups:

| Group | Listed options |
|---|---|
| Laptops | Diagnosis; SSD/RAM/data migration; screen/keyboard/battery replacement; thermal cleaning; OS/drivers/virus cleanup |
| Printers | Installation/Wi-Fi; print-quality correction; paper feed/jam repair; consumables and maintenance |
| Cameras | Setup/demo; firmware/lens checks; sensor/lens/body cleaning |
| Desktop PCs | Custom assembly; performance upgrades; troubleshooting/OS recovery |
| Accessories and power | Dock/accessory compatibility; UPS/power sizing; warranty/service-plan guidance |

Customers choose a category and service, then provide product/model, support preference, optional custom request, name, email, phone and issue description. Support preferences are `store_visit`, `pickup`, `onsite` and `remote`.

`ServicesPage.submitQuery` combines the service, model, preference, phone, custom request and issue text into one newline-separated `issueSummary`. Only category, customer identity and summary are sent as structured fields. The API returns a request ID, and admin staff can update its status. Listed turnaround times are static display copy; the code does not implement appointment allocation, availability checks or guaranteed service times.

### 3.3 Customer profile and greeting

| Feature | Implementation and qualification |
|---|---|
| Profile panel | Displays stored user name, email and provider, or a guest login button |
| Local login | Name/email submission to the API; there is no password, OTP or email ownership verification |
| Offline local profile | Any local login API error causes a browser-only profile with an `offline-...` token |
| Google login | Loads Google Identity Services, gets a credential and sends it to the backend for verification |
| Profile persistence | User and token in localStorage; login popup markers and name/email in sessionStorage |
| Logout | Clears browser user/token/profile data; no server logout or token-revocation request |
| Welcome avatar | Photo and CSS waving-hand overlay below navbar for three seconds after root initialization |
| Login avatar | Same greeting for three seconds whenever login opens |
| Automatic popup | Opens after 20 seconds unless the session popup marker is already set |

Primary files: `auth.service.ts`, `app.ts`, `app.html`, `app.css` and `public/assets/mms-avatar.jpeg`.

### 3.4 Admin operations

The `/admin` route has Overview, Products, Orders, Services and SEO/GEO tabs.

| Area | Implemented behavior |
|---|---|
| Overview | Calculated sales, pending payment count/value, low-stock products, open tickets, fulfilment workload and reserved-order count |
| Products | Create/edit product ID, name, category, use case, price, stock, icon, badge, description, specifications and attached services |
| Product input helpers | Generates a lowercase hyphenated ID; converts comma-separated specifications/services into trimmed arrays |
| Orders | Lists order headers/items and updates order status |
| Payment records | Updates payment status, provider, reference, transaction ID and settlement notes |
| Fulfilment | Updates status, invoice number, tracking ID, serial-number text, assigned staff and notes |
| Services | Lists tickets and changes ticket status |
| Admin token | Saves an optional browser token and sends `X-Admin-Token` on admin API calls |
| SEO/GEO | Shows a static source-readiness checklist and production actions |

Overview formulas are in `admin.page.ts`: sales includes orders with `paymentStatus === 'paid'` **or** `status === 'completed'`; stock risk is `stock <= 3`; open tickets are `new`, `assigned`, `in_progress` or `waiting_customer`; active fulfilment is `reserved`, `packed` or `shipped`. These are operational summaries over loaded arrays, not accounting reports or a separate analytics API.

## 4. Source code locations

### 4.1 Frontend source map

All frontend paths below are under `F:\MMS\mms project\storefront-angular`.

| Exact relative path | Responsibility / useful symbols |
|---|---|
| `src/main.ts` | Browser entry; `bootstrapApplication(App, appConfig)` |
| `src/index.html` | Base HTML, initial metadata, Google client ID meta slot, `<app-root>` |
| `src/styles.css` | Global theme variables, typography and base styles |
| `src/app/app.config.ts` | Router, HttpClient and browser error providers |
| `src/app/app.routes.ts` | Route table and wildcard redirect |
| `src/app/app.ts` | Root UI state, menu/profile/login actions, timers and lifecycle cleanup |
| `src/app/app.html` | Header, navigation, search, profile, router outlet, avatars and login dialog |
| `src/app/app.css` | Shared storefront, admin, service, cart, profile and avatar styling |
| `src/app/commerce-state.service.ts` | Shared commerce models, fallback catalogue, service definitions, signals, filters, cart logic and all commerce/admin HTTP methods |
| `src/app/auth.service.ts` | Auth types, saved profile, local login HTTP call, Google script/credential flow and logout |
| `src/app/seo.service.ts` | Route metadata, canonical URL, JSON-LD, `SITE_ORIGIN`, `SEO_GEO_REQUIREMENTS` |
| `src/app/home.page.ts` | Thin catalogue page component injecting CommerceState |
| `src/app/home.page.html` | Service hub, product filters/cards and placeholder contact footer |
| `src/app/cart.page.ts` | Customer form fields, order submission, success/error handling |
| `src/app/cart.page.html` | Selected products, total and checkout form |
| `src/app/services.page.ts` | Category/service selection and request payload composition |
| `src/app/services.page.html` | Service marketplace cards, turnaround copy and request form |
| `src/app/admin.page.ts` | Dashboard formulas, forms, API subscriptions and status option arrays |
| `src/app/admin.page.html` | Admin tab layouts, tables and editors |
| `public/assets/mms-avatar.jpeg` | Greeting photo |
| `public/robots.txt` | Crawler rules and sitemap reference |
| `public/sitemap.xml` | Static primary-route sitemap |
| `public/llms.txt` | Store/service summary for AI-oriented discovery |
| `public/_headers` | Header directives for hosting systems that support this format |
| `public/favicon.ico` | Site icon |
| `angular.json` | Build/serve configuration, assets and bundle/style budgets |
| `package.json` | Dependencies and pnpm scripts |
| `pnpm-lock.yaml` | Locked frontend dependency resolution |
| `tsconfig.json`, `tsconfig.app.json`, `tsconfig.spec.json` | TypeScript/compiler configuration |
| `.prettierrc`, `.editorconfig` | Formatting conventions |

### 4.2 Backend source map

All backend paths below are under `F:\MMS\mms project\backend-api`.

| Exact relative path | Responsibility / useful symbols |
|---|---|
| `cmd/api/main.go` | Environment values; connect → migrate → seed → start HTTP server |
| `internal/httpapi/server.go` | Store interface, all routes/handlers, input validation, Google verification, admin auth, CORS, security headers and JSON/error helpers |
| `internal/httpapi/server_test.go` | Fake Store and four existing handler tests |
| `internal/store/models.go` | Go request/response structs and camelCase JSON tags |
| `internal/store/postgres.go` | SQL repository, user sessions, catalogue, carts, orders, inventory reservation/release and service persistence |
| `internal/database/database.go` | `Config`, `Connect`, pgx pool initialization and connectivity check |
| `internal/database/migrate.go` | `go:embed` schema and startup execution |
| `internal/database/migrations/001_initial.sql` | Authoritative schema, constraints, additive column updates and indexes |
| `internal/database/seed.go` | Five categories and six sample products; startup upserts |
| `.env.example` | Example database and listen-address values |
| `docker-compose.yml` | Optional local PostgreSQL service and volume |
| `go.mod`, `go.sum` | Backend module, dependency versions and checksums |

The top-level `backend-api/migrations` directory is not the schema file used by `go:embed`. Edit `internal/database/migrations/001_initial.sql` for the current migration mechanism.

### 4.3 Prototype and reference documents

| Absolute path | Role |
|---|---|
| `F:\MMS\mms project\ecommerce-display\index.html` | Original static storefront markup |
| `F:\MMS\mms project\ecommerce-display\styles.css` | Prototype styling |
| `F:\MMS\mms project\ecommerce-display\app.js` | Prototype catalogue/filter/cart display logic |
| `F:\MMS\mms project\ecommerce-display\README.md` | Prototype usage and original scope |
| `F:\MMS\mms project\pending task in mms.txt` | Historical progress and backlog; not proof of current runtime state |
| `F:\MMS\mms project\temp note.txt` | Historical notes; not an authoritative technical specification |
| `F:\MMS\mms project\mms porduct requiremnet.docx` | Existing requirements artifact; not audited for this source-based document |
| `F:\MMS\mms project\Tamil_Nadu_Electronics_Commerce_Project_Management_Documentation.docx` | Existing project-management artifact; not audited here |

Generated/cache/dependency folders such as `node_modules`, `.angular` and `dist` are not the editable application source.

## 5. Frontend code concepts

### Standalone components and dependency injection

`main.ts` bootstraps `App` directly. Components declare their template dependencies in `imports`, for example FormsModule, CurrencyPipe and RouterLink. Shared services use `@Injectable({ providedIn: 'root' })`; `inject(CommerceState)` gives pages the same application-level commerce state.

The project does not use an AppModule. Application-wide providers live in `app.config.ts`.

### Signals and computed state

`signal(...)` stores mutable reactive values such as products, category selections, search input and login visibility. `computed(...)` derives values from these signals: filtered products, selected products, cart total, result title and login state.

For example, `selectedIds` is a `Set<string>`. `toggleProduct` clones that Set, adds or removes an ID, then assigns the new Set with `.set()`. The new collection allows dependent computations and templates to update. No separate Redux-style action/reducer layer is used.

`filteredProducts` combines category, budget, service availability and full product-text checks in one array filter. The current filtering happens in the browser; only the backend product API has an optional single-category query parameter.

### Typed models and JSON contracts

Interfaces such as Product, BackendCart, OrderPayload, OrderResult and ServiceRequestPayload describe expected data. The Category union limits frontend categories to five string identifiers. Backend structs in `models.go` use JSON tags to match camelCase frontend fields, for example database `stock_quantity` → Go `Stock` → JSON `stock`.

TypeScript interfaces do not validate runtime JSON. A successful HTTP response is assumed to match its declared shape.

### Templates, forms and presentation

Templates use Angular `@for`, `@if` and `@empty` blocks; `track product.id` supplies stable list identity. Interpolation displays values, property bindings control disabled/active states, and event bindings invoke handlers. `ngModel` connects form fields to page properties or signal setters.

Prices use CurrencyPipe with INR and zero decimal places. CSS variables provide theme colors; grids, responsive rules, pseudo-elements and keyframes provide layouts, product symbols and the waving overlay. `App` uses `ViewEncapsulation.None`, so its stylesheet also styles routed pages globally.

HTML required/email fields provide some browser/form validation. Submission handlers and backend validation remain separate; there is no comprehensive shared validation library.

### Routing and lifecycle

| URL | Component |
|---|---|
| `/` | HomePage |
| `/services` | ServicesPage |
| `/cart` | CartPage |
| `/admin` | AdminPage |
| Any unmatched path | Redirect to home |

Routes directly import their components; there are no lazy route loaders or auth guards. RouterOutlet renders the active page within the root shell. Some service links use plain `href`, causing a full navigation and reinitializing in-memory state.

`ngOnInit` starts SEO observation and greeting/login timers. `ngOnDestroy` clears timer handles. `SeoService` listens to NavigationEnd via an RxJS filter and updates page metadata.

### HTTP, observables and async functions

HttpClient requests return observables. Components/services subscribe with success/error callbacks and update loading or message state. The Google script loader uses a cached Promise and async/await because it waits for a browser script load before requesting a credential.

The API origin is duplicated as a constant in `commerce-state.service.ts` and `auth.service.ts`: `http://127.0.0.1:8080`. There is no environment-file/proxy configuration in the current API client.

### Browser storage and fallback behavior

| Storage key | Storage | Purpose |
|---|---|---|
| `mms-cart-id` | localStorage | Backend cart ID |
| `mms-session-id` | localStorage | Browser cart-session label |
| `mms-admin-token` | localStorage | Optional shared admin credential |
| `mms-auth-user` | localStorage | Serialized displayed profile |
| `mms-auth-token` | localStorage | Returned session token or offline placeholder |
| `mms-google-client-id` | localStorage | Optional Google configuration fallback |
| `mms-login-name`, `mms-login-email` | sessionStorage | Session profile/prefill information |
| `mms-login-popup-seen` | sessionStorage | Suppress automatic popup for this browser session |

Fallback catalogue data is bundled in JavaScript. Offline cart selection is only in memory; it is not serialized as a durable cart. A stored backend cart ID is not automatically restored at startup: restoration happens when the next add action calls `ensureBackendCart`.

## 6. Backend code concepts

### Package separation and interface-based design

`cmd/api` wires the application together. `internal/httpapi` handles HTTP concerns, `internal/store` holds data contracts and SQL access, and `internal/database` handles connectivity and initial setup. Go's `internal` directory restricts these packages from unrelated external imports.

The HTTP Server depends on a `Store` interface rather than directly depending on pgx. `PostgresStore` implements that interface. Tests supply `fakeStore`, enabling handler tests without PostgreSQL.

### HTTP routing and middleware

`http.NewServeMux` registers method-qualified patterns such as `PUT /api/admin/orders/{id}/status`. `r.PathValue` retrieves path parameters. Admin handlers are wrapped with `adminOnly`; all routes are wrapped by CORS and security-header middleware.

Helpers centralize JSON output and errors. Request bodies are decoded into structs, many handlers reject unknown JSON fields with `DisallowUnknownFields`, and selected text fields are trimmed. Enforcement is uneven: cart creation uses a plain decoder, and status validation only requires a nonempty string.

### SQL repository and connection pooling

`pgxpool.Pool` manages reusable PostgreSQL connections. SQL is written directly, using `$1`, `$2` placeholders for values. Rows are scanned into Go structs; query errors are returned to handlers.

`saveProduct` uses `INSERT ... ON CONFLICT (id) DO UPDATE`, so both POST create and PUT update act as upserts. A PUT to an unknown ID can insert it; POST with an existing ID can overwrite it. There is no ORM entity tracking.

The workflow status helper concatenates an internal column name into SQL; callers currently supply fixed `payment_status` or `fulfillment_status` names. Status values remain bound parameters.

### Transactions, stock protection and historical snapshots

`CreateOrder` begins a transaction, locks each active product row with `FOR UPDATE`, reads the server's current price and decrements stock only where enough quantity remains. It creates the order and order-item rows before committing. Any error returns through a deferred rollback, preventing a partially created order or partially deducted basket.

Order items store product name and unit price snapshots. Later catalogue changes therefore do not change the order's stored item names/prices. Product prices and totals are integer values displayed as whole rupees, not explicit paise amounts; any gateway integration must define currency units.

`releaseReservedInventory` attempts transactional stock restoration when the order status becomes `cancelled`. See the known limitations section before relying on cancellation in production.

### Contexts, timeouts, cleanup and tokens

Request contexts propagate into database calls. Health checks use a two-second timeout; Google verification uses five seconds; the HTTP server has a five-second ReadHeaderTimeout. `defer` closes the pool, rows or request bodies and rolls back unfinished transactions.

Session tokens are 32 cryptographically random bytes encoded as hexadecimal, stored with a 30-day expiry. They are opaque random tokens, not JWTs. The frontend decodes the Google credential only to obtain display fields; the backend performs verification before using Google identity claims.

### Startup schema and seed behavior

`go:embed` packages the SQL migration inside the executable. Each startup executes the same schema script, then the seed statements. `IF NOT EXISTS` supports repeated creation/addition, but this is not a numbered migration runner with a migration-history table, rollback mechanism or coordinated migration locking.

The startup seed uses upserts and overwrites sample product fields, including stock. Restarting the API can reset the six seeded products to their sample quantities and prices. Separate demo seeding from production startup before using real inventory.

## 7. Database design

Authoritative schema: `F:\MMS\mms project\backend-api\internal\database\migrations\001_initial.sql`.

| Table | Key and main columns | Relationships / constraints |
|---|---|---|
| `categories` | Text `id`, label, description, active, sort_order, timestamps | Parent of products and optional service category |
| `products` | Text `id`, category_id, name, use_case, price, stock_quantity, icon, badge, description, specs/services arrays, active, timestamps | Category FK; nonnegative price and stock |
| `users` | Bigserial `id`, name, unique email, optional phone, auth_provider, timestamps | Parent for sessions and nullable customer links |
| `user_sessions` | Text token PK, user_id, provider, expires_at, created_at | User FK with cascade deletion |
| `carts` | Bigserial `id`, optional user_id/session_id, status, timestamps | At least one of user/session must be nonnull |
| `cart_items` | Bigserial `id`, cart_id, product_id, quantity, unit_price, timestamps | Unique cart/product pair; positive quantity; cart deletion cascades |
| `orders` | Bigserial `id`, optional user_id, customer_name/email, order/payment/fulfilment fields, inventory_reserved, total_amount, timestamps | Nonnegative total; user FK |
| `order_items` | Bigserial `id`, order_id, product_id, product_name, quantity, unit_price, created_at | Product FK; positive quantity; order deletion cascades |
| `service_requests` | Bigserial `id`, optional user/product/category links, customer_name/email, issue_summary, status, timestamps | Default status `new` |

```mermaid
erDiagram
    CATEGORIES ||--o{ PRODUCTS : groups
    USERS ||--o{ USER_SESSIONS : owns
    USERS o|--o{ CARTS : may_own
    CARTS ||--o{ CART_ITEMS : contains
    PRODUCTS ||--o{ CART_ITEMS : selected
    USERS o|--o{ ORDERS : may_place
    ORDERS ||--o{ ORDER_ITEMS : contains
    PRODUCTS ||--o{ ORDER_ITEMS : referenced
    USERS o|--o{ SERVICE_REQUESTS : may_request
    PRODUCTS o|--o{ SERVICE_REQUESTS : may_reference
    CATEGORIES o|--o{ SERVICE_REQUESTS : may_classify
```

Explicit secondary indexes cover product category, cart-item cart, order user, service status, session user and session expiry. Primary/unique constraints also supply their own indexes.

The nullable user IDs are schema foundations: current cart/order/service creation does not associate the request with an authenticated user. Service contact/model/mode details are embedded in summary text. Serial numbers, invoice and tracking data are order-level text, not normalized inventory-unit or shipment records.

## 8. API reference

**Local base:** `http://127.0.0.1:8080`  
**Implementation:** `internal/httpapi/server.go`  
**Persistence:** `internal/store/postgres.go`  
**Payload/response fields:** `internal/store/models.go`

JSON responses use `Content-Type: application/json`. Error bodies have the form `{"error":"message"}`. Admin routes require `X-Admin-Token` only when a nonempty backend ADMIN_TOKEN is configured. Public routes do not currently require the issued customer session token.

### 8.1 Catalogue, login, cart and customer submissions

| Method | Path | Input / behavior | Success |
|---|---|---|---|
| GET | `/healthz` | Checks database reachability | 200 `{"status":"ok"}` |
| POST | `/api/auth/login` | name, email, provider; idToken required for google | 201 LoginResult |
| GET | `/api/categories` | Active categories ordered by sort order/label | 200 category array |
| GET | `/api/products` | Active products; optional `?category=laptops` | 200 product array |
| POST | `/api/carts` | `{"sessionId":"browser-session"}` | 201 Cart |
| GET | `/api/carts/{id}` | Positive numeric cart ID | 200 Cart |
| POST | `/api/carts/{id}/items` | productId and quantity; repeated product increments quantity | 200 updated Cart |
| PUT | `/api/carts/{id}/items/{productID}` | quantity; zero removes item | 200 updated Cart |
| DELETE | `/api/carts/{id}/items/{productID}` | Removes cart item | 200 updated Cart |
| POST | `/api/orders` | Customer fields, paymentMethod and product/quantity items | 201 Order |
| POST | `/api/service-requests` | Customer fields, optional product/category and required summary | 201 ServiceRequest |

Cart POST quantity zero is normalized to one in the store; negative quantities are rejected by the handler. Order quantities must be strictly positive. Cart APIs support quantities, while the current storefront submits quantity one per selected product.

### 8.2 Admin endpoints

| Method | Path | Input / response |
|---|---|---|
| POST | `/api/admin/products` | ProductInput → 201 Product; ID required |
| PUT | `/api/admin/products/{id}` | ProductInput → 200 Product; path ID used |
| GET | `/api/admin/orders` | 200 Order array with items |
| PUT | `/api/admin/orders/{id}/status` | StatusInput → 200 Order |
| PUT | `/api/admin/orders/{id}/payment-status` | StatusInput → 200 Order |
| PUT | `/api/admin/orders/{id}/payment-details` | PaymentDetailsInput → 200 Order |
| PUT | `/api/admin/orders/{id}/fulfillment-status` | StatusInput → 200 Order |
| PUT | `/api/admin/orders/{id}/fulfillment-details` | FulfillmentInput → 200 Order |
| GET | `/api/admin/service-requests` | 200 ServiceRequest array |
| PUT | `/api/admin/service-requests/{id}/status` | StatusInput → 200 ServiceRequest |

### 8.3 Payload examples

Order creation:

```json
{
  "customerName": "Example Customer",
  "customerEmail": "customer@example.com",
  "paymentMethod": "pay_later",
  "items": [{ "productId": "lap-student-pro", "quantity": 1 }]
}
```

Payment methods accepted by the API are `pay_later`, `upi` and `card_terminal`. Client-supplied prices are not part of this contract; the server reads product prices.

Product create/update:

```json
{
  "id": "lap-student-pro",
  "name": "Student Performance Laptop",
  "category": "laptops",
  "useCase": "Students and families",
  "price": 48990,
  "stock": 8,
  "icon": "laptop",
  "badge": "Setup ready",
  "description": "Laptop with local setup support.",
  "specs": ["16GB RAM", "512GB SSD"],
  "services": ["OS setup", "Data migration"]
}
```

The backend additionally accepts optional `active`; the frontend ProductInput editor does not expose it. A new category requires a valid database category ID; there is no category-management write API.

Service creation:

```json
{
  "customerName": "Example Customer",
  "customerEmail": "customer@example.com",
  "categoryId": "laptops",
  "issueSummary": "Service: Diagnosis\nProduct/model: Example laptop\nIssue: Will not boot"
}
```

Status update: `{"status":"confirmed"}`. Payment details accept `paymentProvider`, `paymentReference`, `transactionId`, `settlementNotes`. Fulfilment details accept `invoiceNumber`, `trackingId`, `serialNumbers`, `assignedStaff`, `fulfillmentNotes`. These detail fields are trimmed strings; saving a reference does not contact a gateway or courier.

### 8.4 Error handling

| HTTP status | Meaning in current handlers |
|---|---|
| 400 | Malformed/unsupported input, invalid path ID or missing required values |
| 401 | Admin token missing/wrong, Google configuration absent or invalid Google credential |
| 404 | Store ErrNotFound on handlers using writeStoreError |
| 409 | Store ErrInsufficientStock during order creation |
| 500 | Database/store failure or other unclassified server error |
| 503 | Database health check failed |
| 204 | CORS preflight OPTIONS |

Not every database validation failure maps to a 400/404; for example, invalid product category foreign keys can produce a generic 500. Several frontend error messages say the backend is unavailable even when an API validation, authorization or server error caused the failure.

## 9. Business workflows

### 9.1 Catalogue and cart

1. CommerceState initializes with five fallback categories and six fallback products.
2. Independent GET requests try to replace those arrays with nonempty backend results.
3. Browser-side computed filtering determines displayed products.
4. Add/remove changes selectedIds and attempts backend cart synchronization.
5. The visible cart derives products and prices from the catalogue and selected IDs, not backend quantities or backend totalAmount.
6. Checkout posts those selected products directly; it does not submit a cart ID or convert/close the server cart.

### 9.2 Order and stock reservation

1. Customer submits identity, payment preference and product IDs/quantities.
2. Handler trims input and checks payment method, nonempty items and positive quantities.
3. Store begins a transaction and locks active product rows.
4. Server price lookup determines item totals; conditional stock updates prevent negative quantities.
5. Order starts with order status `pending`, payment status `pending`, fulfilment `reserved` and inventoryReserved `true`.
6. Product-name/price snapshots are inserted into order_items; the transaction commits.
7. UI displays the order ID and clears local selection/cart ID. The backend cart remains stored.

No payment is collected at this point. No delivery address, tax calculation, shipping quote or automated customer notification is implemented.

### 9.3 Admin status choices

| Workflow | Options presented by AdminPage |
|---|---|
| Order | pending, confirmed, packed, shipped, completed, cancelled |
| Payment | pending, paid, failed, refunded |
| Fulfilment | reserved, packed, shipped, delivered, cancelled |
| Service | new, assigned, in_progress, waiting_customer, resolved, closed |

These are UI option lists, not an enforced backend state machine. The backend accepts any nonempty status text, and order, payment and fulfilment changes are largely independent. Setting payment to refunded records a value; it does not initiate a refund. Changing fulfilment to cancelled alone does not run the order-cancellation inventory-release path.

### 9.4 Service ticket

Customer chooses support → page builds a text summary → POST creates a `new` service request → admin loads tickets → staff changes status. There is no customer ticket-history lookup, technician scheduling, service pricing, file upload or automated progress notification.

## 10. Authentication and security

### Implemented controls

- Google login validates the credential through `idtoken.Validate` with configured audience and requires a verified email claim. The backend replaces submitted name/email with verified claims.
- An optional shared ADMIN_TOKEN gates all registered admin API handlers through X-Admin-Token.
- SQL values use bind parameters; foreign keys, uniqueness and quantity/price checks enforce some data integrity.
- API responses include X-Frame-Options, X-Content-Type-Options, Referrer-Policy and Permissions-Policy. HSTS is added when TLS is present or X-Forwarded-Proto says HTTPS.
- Health and Google calls have explicit timeouts; the server sets ReadHeaderTimeout.

### Current authorization model

Local login is profile registration by supplied name/email. It does not prove ownership of the email address. Google verification is implemented, but the generated backend session token is not attached to commerce requests or checked by an authorization middleware. A stored profile is therefore not a protected customer account session for cart/order access.

There is no role-based admin authorization or frontend route guard. If ADMIN_TOKEN is empty, admin API access is open. Customer cart read/update routes do not enforce owner checks against the session label or user. Browser logout does not delete server sessions.

CORS currently allows exactly `http://127.0.0.1:4200`, methods GET/POST/PUT/DELETE/OPTIONS and headers Content-Type/X-Admin-Token. `http://localhost:4200` is a different origin and is not in that policy. CORS is a browser restriction, not authorization.

For deployment, the material missing controls are verified customer identity for local login, enforced sessions/ownership, staff roles, secure secret/session handling, constrained workflow transitions, request size/rate limits and audit logging. These are observed implementation gaps, not features delivered by this documentation.

## 11. SEO and GEO

| Area | Source implementation | Current qualification |
|---|---|---|
| Initial metadata | `src/index.html` | Homepage metadata supplied in base HTML |
| Per-route metadata | `SeoService.applyRouteSeo` | Browser updates title, description, keywords, Open Graph and Twitter metadata |
| Canonical URLs | `syncCanonical`, SITE_ORIGIN | Set the canonical origin when MMS has its own public address |
| Structured data | `syncJsonLd` | Store-level JSON-LD; not per-product Product/Offer data |
| robots.txt | `public/robots.txt` | Generic cart/admin-style exclusions and separate AI crawler allow groups |
| Sitemap | `public/sitemap.xml` | Static home, services and cart URLs; no product/image sitemap |
| AI-oriented summary | `public/llms.txt` | Static store and services summary |
| Static headers | `public/_headers` | Requires a host that supports this file; includes HSTS |
| Admin checklist | SEO_GEO_REQUIREMENTS | Static readiness labels, not an automated live-site scanner |

The application is client-rendered. No Angular SSR/prerender configuration is present, so route-specific tags generated by JavaScript are not equivalent to server-rendered route HTML. The code alone does not establish live crawlability, indexing or AI answer visibility.

Source inconsistencies to resolve before launch: SeoService writes `index, follow` for every route including `/admin` and `/cart`; robots rules use trailing-slash paths while Angular routes do not; specific AI groups contain their own Allow rules without repeating generic exclusions; the sitemap includes cart. There is also no configured social preview image despite the large-image Twitter card setting. Confirm final production brand/domain and crawl policies, then align these files and hosting behavior.

## 12. Setup and build

### 12.1 Requirements

- Go compatible with the project's `go 1.26.5` directive.
- Node.js suitable for the declared Angular toolchain and pnpm `11.25.0`.
- A reachable PostgreSQL database; the provided Compose service uses version 18.
- Optional Docker Compose for the local database.
- A Google Web Client ID if testing Google login.

### 12.2 Database and backend

From a PowerShell terminal, optionally start the included local database:

```powershell
Set-Location 'F:\MMS\mms project\backend-api'
docker compose up -d postgres
```

Alternatively provision `mms_commerce` in an existing PostgreSQL instance. Then run:

```powershell
Set-Location 'F:\MMS\mms project\backend-api'
$env:DATABASE_URL = 'postgres://postgres:postgres@localhost:5432/mms_commerce?sslmode=disable'
$env:HTTP_ADDR = ':8080'
$env:ADMIN_TOKEN = 'replace-with-your-local-admin-token'
# Set this only when testing Google login:
$env:GOOGLE_CLIENT_ID = 'YOUR_GOOGLE_WEB_CLIENT_ID.apps.googleusercontent.com'
go run ./cmd/api
```

The shown database credentials are local demo defaults already in the project. `.env.example` is a reference: main.go reads process environment variables and does not automatically load a `.env` file. Startup must connect and ping the database successfully before schema/seed execution or HTTP serving.

| Variable | Read by | Default / requirement |
|---|---|---|
| DATABASE_URL | `cmd/api/main.go` | Local demo PostgreSQL URL when unset |
| HTTP_ADDR | `cmd/api/main.go` | `:8080`, binds all interfaces unless changed |
| ADMIN_TOKEN | `adminOnly` | Empty means admin APIs are open |
| GOOGLE_CLIENT_ID | `verifyGoogleLogin` | Required for Google provider login |

Use a separate terminal to check:

```powershell
Invoke-RestMethod 'http://127.0.0.1:8080/healthz'
Invoke-RestMethod 'http://127.0.0.1:8080/api/products'
```

### 12.3 Frontend

```powershell
Set-Location 'F:\MMS\mms project\storefront-angular'
pnpm install --frozen-lockfile
pnpm start --host 127.0.0.1
```

Open `http://127.0.0.1:4200` to match backend CORS. If pnpm is not on PATH, the existing project README uses this machine's bundled executable:

```powershell
& 'C:\Users\User\.cache\codex-runtimes\codex-primary-runtime\dependencies\bin\fallback\pnpm.cmd' start --host 127.0.0.1
```

For Google login, set the `google-signin-client_id` meta content in `src/index.html`, or the browser-local `mms-google-client-id` fallback. Use the same client ID on the backend and configure the intended browser origin in Google OAuth settings. The checked-in meta content is currently empty.

To use protected admin APIs, open `/admin`, enter the configured ADMIN_TOKEN in the admin token field and save it for that browser.

### 12.4 Production build and hosting

```powershell
Set-Location 'F:\MMS\mms project\storefront-angular'
pnpm build
```

Angular emits the build under `dist/storefront-angular`; deploy the generated browser output. Production config hashes output names and enforces initial bundle budgets of 500 kB warning/1 MB error, and component CSS budgets of 32 kB warning/40 kB error.

```powershell
Set-Location 'F:\MMS\mms project\backend-api'
go build -o mms-api.exe ./cmd/api
```

Hosting must supply SPA fallback for `/services`, `/cart` and `/admin`, HTTPS termination and redirects, database configuration and backups, and a running API process. Update both frontend API constants and backend CORS for the production origin. Confirm whether the host interprets `_headers`; copying the file alone does not configure every web server. The supplied Compose file runs only PostgreSQL, not the complete application.

## 13. Tests and verification

Existing tests are in `F:\MMS\mms project\backend-api\internal\httpapi\server_test.go`:

| Test | What it checks |
|---|---|
| TestAdminTokenProtectsAdminRoutes | Missing token denied and matching token accepted on an admin route |
| TestCreateOrderInsufficientStockReturnsConflict | Fake store stock error becomes HTTP 409 |
| TestUpdatePaymentDetailsTrimsInput | Payment provider and transaction ID are trimmed before store call |
| TestUpdateFulfillmentDetailsTrimsInput | Invoice and tracking ID are trimmed before store call |

Run backend tests with `go test ./...` from backend-api. These fake-store tests do not verify PostgreSQL migrations, transaction behavior, cancellation, Google network verification or actual payment processing.

Frontend `package.json` contains a test script invoking `ng test`, but `angular.json` currently defines build and serve only, without a test target. No frontend spec files are present in the inspected application source. `pnpm build` validates the production compilation/templates; it is not a browser end-to-end test.

Current command results for this documentation snapshot are recorded in [VERIFICATION.md](VERIFICATION.md). Live database, Google credential and browser-flow checks must be tracked separately from compile/handler tests.

Recommended next integration coverage: multi-item order rollback on insufficient stock, simultaneous stock contention, cancellation restoring stock exactly once, restart seed effects, owner authorization and cart quantity/reload behavior. These tests have not been added as part of this documentation task.

## 14. Known limitations and unfinished work

### Data correctness and business workflow

1. **Startup overwrites demo inventory.** Seed upserts reset stock/prices for the six sample products on every startup. Make seeding explicit before using production data.
2. **Cancellation needs live database verification and repair.** `releaseReservedInventory` iterates an open query result and calls `tx.Exec` on the same transaction connection inside that loop. This can encounter a busy pgx connection. It also commits inventory release before `UpdateOrderStatus` updates the order status in a separate statement, so cancellation is not one atomic operation. Source existence does not establish working cancellation.
3. **Workflow changes are not constrained.** Status strings have no backend allowlist/transition rules. Changing fulfilment directly to cancelled does not release stock; reopening a cancelled order does not reserve stock again. Delivered orders still retain the reservation flag unless other code changes it.
4. **No reservation timeout/idempotency.** Unpaid reservations have no expiry job, and repeated order POSTs have no idempotency key. There is no retry handling for concurrent transaction deadlocks.
5. **Cart state has two representations.** Backend quantities can exceed one; frontend selection uses a Set and quantity-one checkout. Backend carts are not cleared/converted after order success, and initial restoration is lazy. Rapid initial add requests are not serialized, and offline selection is lost on reload.
6. **Empty catalogue results are not robustly modeled.** Store list methods can return nil slices encoded as null, while frontend code expects arrays. Empty arrays are not used to replace the fallback catalogue. An empty real catalogue may therefore still show demo products.
7. **Manual payment and fulfilment records only.** No gateway checkout, webhook/signature handling, settlement synchronization, actual refund, generated invoice or courier integration exists. Serial numbers are free text.
8. **Inventory is a product count.** There is no warehouse/location ledger, stock-movement audit, normalized serial/batch tracking, purchase order, supplier or return-stock module.

### Identity, UX and deployment

9. Local profile login is unverified, customer tokens are not enforced, cart ownership is unchecked, and staff roles are absent. See section 10.
10. Error messages often classify all failures as API downtime. Form/backend validation and null response handling need improvement.
11. The header advertises service search without filtering services. Full-page service links can discard in-memory selections.
12. Footer company/social links, email and phone are placeholders. Product imagery uses CSS symbols rather than uploaded product photographs.
13. There are no dedicated product detail/category URLs, customer order/ticket history, address book, delivery calculation, tax engine, coupon, review, wishlist or notification module in the inspected implementation.
14. API URLs, CORS, SEO origin and Google configuration require environment-specific deployment work. There is no complete deployment pipeline, backend graceful-shutdown handling or application monitoring configuration in the inspected source.
15. The SEO/GEO readiness tab is a source checklist. Client-rendered metadata, crawl-policy inconsistencies and hosting settings remain launch work.

Historical frontend README text says backend/admin/checkout are deferred; those sections no longer match current code. Do not treat every historical “next phase” item as still absent, or every progress-note completion claim as a live test result.

## 15. Maintenance guide

| Intended change | Start here | Related files / checks |
|---|---|---|
| Change branding/header/login layout | `src/app/app.html`, `app.css` | `app.ts`, `src/styles.css` |
| Adjust avatar duration | `src/app/app.ts` | 3000 ms timers; CSS animation in app.css |
| Replace avatar photo | `public/assets/mms-avatar.jpeg` | Image references in app.html |
| Change product filters | `CommerceState.filteredProducts` | Controls in home.page.html |
| Add service options | `CommerceState.serviceGroups` | ServicesPage selection defaults and template |
| Add a category | Category union/fallbacks in commerce-state.service.ts | DB categories/seed, admin options and templates |
| Change product model | `internal/store/models.go` and SQL schema | postgres.go queries, frontend interfaces and admin form |
| Add an API endpoint | Store interface and Routes in server.go | models.go, PostgresStore method, HTTP tests and client wrapper |
| Change inventory/order behavior | `PostgresStore.CreateOrder`, `releaseReservedInventory` | Schema, handler mapping, cart/admin UI and database integration tests |
| Implement payment gateway | Order/payment contracts and cart submission | New provider integration, server verification/webhooks and unit conversion |
| Add true customer/staff auth | server.go auth middleware and session repository | AuthService, route guards, ownership checks and storage design |
| Change API environment | API_BASE_URL in both frontend services | Backend CORS and hosting/proxy configuration |
| Change SEO domain/metadata | `src/app/seo.service.ts`, `src/index.html` | robots.txt, sitemap.xml, llms.txt and host rules |
| Change dashboard metrics | Getters in `src/app/admin.page.ts` | admin.page.html and backend pagination/aggregation if needed |
| Change schema | `internal/database/migrations/001_initial.sql` | migrate.go; introduce versioned migrations for controlled production changes |

Keep request/response structs, TypeScript interfaces, SQL queries and UI fields aligned whenever a contract changes. Re-run backend tests after API changes and the Angular production build after frontend changes; verify database-affecting behavior against PostgreSQL rather than relying on fake-store tests.
