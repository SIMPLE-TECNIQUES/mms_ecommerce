# MMS Backend API

Go + PostgreSQL backend foundation for the MMS Electronics ecommerce platform.

## Included now

- PostgreSQL connection using `DATABASE_URL`
- Versioned database migrations on startup (`internal/database/migrations/NNN_*.sql`, tracked in `schema_migrations`)
- Seed data matching the Angular storefront catalogue
- Health endpoint
- Category and product read APIs
- Admin product create/update APIs
- Cart create/read/add/update/remove APIs
- Order creation API with server-side product price lookup
- Service request creation API
- Local login/session API
- Google login payload support with required Google ID token
- Staff/admin roles for verified Google accounts (`ADMIN_EMAILS`, `STAFF_EMAILS`, users API)
- Session check (`GET /api/auth/me`) and server-side logout (`POST /api/auth/logout`)
- Enforced order, payment, fulfilment and service status values and transition rules
- Atomic cancellation that returns reserved stock exactly once
- Seed data that never overwrites existing products (stock and prices survive restarts)
- Graceful shutdown, request size limit, configurable CORS origins
- PostgreSQL integration tests for stock, cancellation, workflow rules and roles
- Razorpay online payment: checkout order creation, signature verification and signed webhooks
- Razorpay refunds from Admin (full or partial), kept in sync by refund webhooks
- Unpaid reservations expire and release stock automatically
- Idempotent checkout (`Idempotency-Key` header): a double click or retry never creates two orders
- Carts, orders and service requests linked to the signed-in customer; customer history API
- Private carts: a cart can only be read or changed with the browser's cart session id
- Product photos (`imageUrl`), product detail API and a product image sitemap

## Run locally

Create a PostgreSQL database named `mms_commerce`, then run:

```powershell
$env:APP_ENV = 'local'
$env:HTTP_ADDR = '127.0.0.1:8080'
$env:DATABASE_URL = 'postgres://postgres:postgres@localhost:5432/mms_commerce?sslmode=disable'
$env:GOOGLE_CLIENT_ID = 'YOUR_GOOGLE_WEB_CLIENT_ID.apps.googleusercontent.com'
$env:ADMIN_EMAILS = 'owner@example.com'
$env:ADMIN_EMAILS = 'owner@example.com'
go run ./cmd/api
```

## Configuration

| Variable | Default | Purpose |
|---|---|---|
| `APP_ENV` | `production` | `local` allows loopback-only development. Production requires a Google client ID and named administrator. |
| `DATABASE_URL` | local `mms_commerce` URL | PostgreSQL connection |
| `HTTP_ADDR` | `127.0.0.1:8080` | Listen address. Local mode requires a loopback IP. |
| `GOOGLE_CLIENT_ID` | empty | Required for Google sign-in (same value as the Angular meta tag) |
| `ADMIN_TOKEN` | empty | Optional local development token sent as `X-Admin-Token`. Production rejects this setting. |
| `ADMIN_EMAILS` | empty | Comma-separated Google emails promoted to `admin` on sign-in |
| `STAFF_EMAILS` | empty | Comma-separated Google emails promoted to `staff` on sign-in |
| `CORS_ALLOWED_ORIGINS` | `http://127.0.0.1:4200,http://localhost:4200` | Comma-separated browser origins allowed to call the API |
| `SEED_DEMO_PRODUCTS` | `true` | Set `false` in production so the six sample products are never inserted |
| `RAZORPAY_KEY_ID` | empty | Razorpay key id (`rzp_test_…` or `rzp_live_…`). Online payment is offered only when this and the secret are set |
| `RAZORPAY_KEY_SECRET` | empty | Razorpay key secret. Server only; never put it in the Angular app |
| `RAZORPAY_WEBHOOK_SECRET` | empty | Secret you type when creating the webhook in the Razorpay dashboard (not the key secret) |
| `ORDER_RESERVATION_TTL` | `48h` | How long a pay-later / UPI / card-terminal order holds stock unless staff confirm it or it is paid. `0` = never expire |
| `ONLINE_PAYMENT_TTL` | `30m` | How long a Razorpay order holds stock while the customer pays. `0` = never expire |
| `PUBLIC_SITE_ORIGIN` | Set explicitly before deployment | MMS storefront origin used in `/api/sitemap-products.xml` |

`main.go` reads process environment variables; it does not load `.env` automatically.

## Access control

- **Customers** need no sign-in for catalogue, cart, checkout and service requests.
- **Staff** (`staff` role) can list and update orders, payments, fulfilment and service tickets.
- **Admins** (`admin` role) can also create/edit products, change user roles, and issue refunds.
- Staff and admin rights only apply to sessions created by a **verified Google sign-in**. Local
  name/email login never grants staff access because it does not prove email ownership.
- Admin requests send `Authorization: Bearer <session token>` automatically after Google sign-in.
  Without credentials the API returns `401`. Verified accounts without sufficient access get `403`.
- For local testing, `start-mms.cmd` sets `APP_ENV=local` and binds to loopback. Set ADMIN_EMAILS before launching and sign in with Google. The launcher disables shared tokens.

### Configure named production accounts

MMS Computers is in development and has no registered public domain. To test sign-in locally,
register `http://localhost` and `http://localhost:4200` under **Authorized JavaScript origins**,
set the Google client ID and named accounts, and use `start-mms.cmd`. Open
`http://localhost:4200` after starting the storefront. Configure a production origin once
MMS has a public HTTPS address.

1. In your Google OAuth web client, add the storefront origin to **Authorized JavaScript origins**.
   Use the exact scheme, hostname, and port of each origin you intend to support.
2. Set `APP_ENV=production`, `GOOGLE_CLIENT_ID` to the web client's ID, and `ADMIN_EMAILS` to your
   administrator's Google email. Set `STAFF_EMAILS` to an optional comma-separated list of staff
   Google emails. Leave `ADMIN_TOKEN` unset.
3. Put the same public client ID in `google-signin-client_id` in `storefront-angular/src/index.html`,
   then rebuild the storefront and restart the API. The OAuth client secret is not used by this flow.
4. Sign in with Google and open `/admin`. Configured users acquire their role on sign-in.
   To revoke a configured user's access, remove their email from the environment list, restart the
   API, and change their stored role to `customer` in **Admin → Users** using another admin account.

## Online payment (Razorpay)

### Sandbox verification

1. Switch the Razorpay Dashboard to **Test Mode**, then open **Account & Settings → API Keys**.
   Use an existing test key pair or generate one. The Key ID should start with `rzp_test_`.
   [Razorpay API keys](https://razorpay.com/docs/payments/dashboard/account-settings/api-keys/)
2. Stop the running MMS API before starting it with the Test Mode keys. In the PowerShell session
   that will run `start-mms.cmd`, set `RAZORPAY_KEY_ID` and `RAZORPAY_KEY_SECRET` and keep your MMS
   `GOOGLE_CLIENT_ID`, `ADMIN_EMAILS` and `STAFF_EMAILS` settings. Leave the storefront running.
   From another PowerShell window, run `curl.exe http://127.0.0.1:8080/api/payments/config` and check
   that Razorpay returns `enabled: true` and `testMode: true`.
3. Add an in-stock product to the local cart and choose **Pay online now**. Use a Razorpay test card.
   Check a successful payment and a failed or dismissed attempt followed by **Pay now**. In
   **Admin → Orders**, match the MMS order, amount and Razorpay payment ID against the captured
   payment in Razorpay. **Verify with Razorpay** can reconcile a captured payment by its `pay_` ID.
   [Razorpay test cards](https://razorpay.com/docs/payments/payments/test-card-details/)
4. On an isolated HTTPS staging API configured with the same test keys, register
   `https://<staging-host>/api/payments/razorpay/webhook` in **Account & Settings → Webhooks**.
   Set the same webhook secret in the Dashboard and `RAZORPAY_WEBHOOK_SECRET` on staging.
   Subscribe to `payment.captured`, `payment.failed`, `order.paid`, `refund.created`,
   `refund.processed` and `refund.failed`. Razorpay requires a publicly reachable webhook URL.
   [Razorpay webhook setup](https://razorpay.com/docs/webhooks/setup-edit-payments/)
5. Verify that a captured payment appears on the staging order through its webhook. Use two test
   orders to check a full refund and a partial refund followed by a refund of the remaining amount.
   Check Razorpay's test payment and refund records against MMS `paid`, `partially_refunded` and
   `refunded` statuses.

How it works: `POST /api/orders` with `"paymentMethod": "razorpay"` reserves stock, creates the
store order and a Razorpay order for the same amount in paise (rupees × 100), and returns a
`payment` object. The browser opens Razorpay Checkout and posts the result to
`POST /api/payments/razorpay/verify`. The API checks the HMAC signature, fetches the Razorpay payment
and verifies that the capture matches the stored order, amount and currency. If gateway order
creation returns an uncertain response, retrying checkout with the same details can recover the
gateway order by receipt while the stock reservation is still valid. A payment that arrives after the order was
cancelled (for example, its reservation expired) is still recorded as paid, and a settlement note
tells staff to refund it or re-confirm the order.

### Refunds

Admins refund an online payment from **Admin → Orders → Refund…** (full or partial, whole rupees),
or by API:

```text
POST /api/admin/orders/{id}/refunds   {"amount": 1500, "reason": "Returned unopened"}   admin only
GET  /api/admin/orders/{id}/refunds                                                     staff and admin
```

Leave `amount` out (or `0`) to refund everything not yet refunded. The API checks the order was paid
through Razorpay, locks the order so two people cannot refund the same money twice, saves the
refund as `requested`, then calls Razorpay's refund API for the order's payment (`transactionId`).

| Result | HTTP | What is stored |
|---|---|---|
| Razorpay accepts | 201 | `pending` (money on its way) or `processed` |
| Razorpay refuses (for example "payment not captured") | 502 with Razorpay's reason | `failed`; the amount can be refunded again |
| No answer from Razorpay (timeout) | 202 | stays `requested`; the `refund.*` webhook fills it in. Check the Razorpay dashboard before retrying |
| Not paid online, nothing left, amount too high | 409 | nothing |

Refund webhooks keep each refund current, never move a refund backwards, and also record refunds
made directly in the Razorpay dashboard. When processed refunds add up to part of the order the
payment status becomes `partially_refunded`; when they cover the whole order, `refunded`. The order's
`refundedAmount` and settlement notes are updated each time. Refunds do not change the order or
fulfilment status, and do not return stock: cancel the order (or restock the product) separately
if the goods come back.

Orders paid in the store, by UPI on confirmation or by card terminal are refunded outside the
system; record that with the payment status (`partially_refunded` or `refunded`).

## Stock reservations and expiry

Every order reserves stock when it is placed. A background job runs every minute and cancels
orders that are still `pending`, unpaid (`pending`/`failed`) and past `reservation_expires_at`,
returning their stock. Confirming an order (status `confirmed` or later) or recording it as paid
stops the clock. Orders created before this feature have no expiry.

## Database migrations

Migrations live in `internal/database/migrations/` and are embedded in the binary. Each
`NNN_description.sql` runs once, in order, inside a transaction, and is recorded in the
`schema_migrations` table; an advisory lock stops two API instances migrating at once. To change the
schema, add the next file (for example `004_delivery_address.sql`). Never edit a migration that has
already run on a shared or production database. `001_initial.sql` is re-runnable so databases created
before versioning upgrade cleanly.

Current files: `001_initial.sql`, `002_customers_payments_expiry.sql`, `003_refunds.sql` (refunds
table and `orders.refunded_amount`).

## Customer accounts

- Carts, orders and service requests created with `Authorization: Bearer <session>` are linked to
  that customer.
- `GET /api/me/orders` and `GET /api/me/service-requests` return the customer's history: records
  linked to their account plus records placed under their email address. They require a **Google**
  sign-in, because the quick name/email login does not prove the email belongs to the visitor.
- Carts are private: every cart request must send `X-Cart-Session` with the session id the cart
  was created with (the Angular app does this). Other carts answer 404.

## Tests

```powershell
go test ./...                       # handler tests (no database needed)

# PostgreSQL integration tests. They DELETE ALL DATA in the target database, so use a
# separate database whose name contains "test".
createdb -U postgres mms_test
$env:TEST_DATABASE_URL = 'postgres://postgres:postgres@localhost:5432/mms_test?sslmode=disable'
go test ./... -count=1
```

Without `TEST_DATABASE_URL` the integration tests are skipped.

The API listens on:

```text
http://127.0.0.1:8080
```

## Endpoints

```text
GET /healthz
POST /api/auth/login
GET /api/auth/me
POST /api/auth/logout
GET /api/categories
GET /api/products
GET /api/products?category=laptops
GET /api/products/{id}
GET /api/sitemap-products.xml
GET /api/me/orders
GET /api/me/service-requests
GET /api/payments/config
POST /api/payments/razorpay/verify
POST /api/payments/razorpay/webhook
GET /api/admin/orders/{id}/refunds
POST /api/admin/orders/{id}/refunds
POST /api/admin/products
PUT /api/admin/products/{id}
GET /api/admin/orders
PUT /api/admin/orders/{id}/status
PUT /api/admin/orders/{id}/payment-status
PUT /api/admin/orders/{id}/payment-details
PUT /api/admin/orders/{id}/fulfillment-status
PUT /api/admin/orders/{id}/fulfillment-details
GET /api/admin/service-requests
PUT /api/admin/service-requests/{id}/status
GET /api/admin/users
PUT /api/admin/users/{id}/role
POST /api/carts
GET /api/carts/{id}
POST /api/carts/{id}/items
PUT /api/carts/{id}/items/{productID}
DELETE /api/carts/{id}/items/{productID}
POST /api/orders
POST /api/service-requests
```

See **Access control** above for who can call the admin endpoints.

**Admin → Products → Find product details** looks up an exact barcode or brand and manufacturer
part number in Icecat. It fills a draft with catalog details and keeps the selling price and stock
from the MMS form. The draft is saved only when the admin selects **Save Product**.

Model-name lookup reads Samsung India's smartphone index and product pages directly. Enter
`Samsung Galaxy F70e` and the serial number or model code. The browser can select an exact
manufacturer model code from the returned variants. If no code matches, choose the variant before
saving. Device serials stay in the form. This lookup uses
no catalog credentials. Barcode and exact part-number lookup remain available for Icecat products.

The lookup defaults to Icecat's public demo account. For ongoing catalog use, set an
authorized `ICECAT_USERNAME` or `ICECAT_API_TOKEN` on the API. Set `ICECAT_CONTENT_TOKEN` when
provided for your media access. The available photos and specifications depend on the account's
catalog access. [Icecat Product JSON guide](https://iceclog.com/manual-for-icecat-json-product-requests/)

When updating a product, send the `stockVersion` returned with the product you opened for editing.
If stock changes before saving, `PUT /api/admin/products/{id}` returns HTTP 409 with `currentStock`
and the new `stockVersion`. Review the current quantity before making another adjustment. Requests
without a version can update product details when the submitted quantity matches current stock.

Status values accepted by the admin status endpoints, and allowed changes:

| Workflow | Values | Rules |
|---|---|---|
| Order | pending, confirmed, packed, shipped, completed, cancelled | Forward only (steps may be skipped). Cancel any time before completed. completed/cancelled are final. |
| Fulfilment | reserved, packed, shipped, delivered, cancelled | Forward only. Cancel before delivered. Cancelling fulfilment also cancels the order. |
| Payment | pending, paid, failed, partially_refunded, refunded | pending → paid/failed, failed → pending/paid, paid → partially_refunded/refunded, partially_refunded → refunded. Recording a status never moves money; Razorpay refunds (above) set it automatically. |
| Service ticket | new, assigned, in_progress, waiting_customer, resolved, closed | Any listed value. |

Cancelling returns the order's reserved stock in the same transaction, exactly once. Completing or
delivering an order clears its reservation flag. Rejected changes return HTTP 409 with the reason.

Create/update product payload:

```json
{
  "id": "lap-student-pro",
  "name": "Student Performance Laptop",
  "category": "laptops",
  "useCase": "Students and families",
  "price": 48990,
  "icon": "laptop",
  "badge": "Setup ready",
  "description": "Balanced notebook for classes, online exams, documents, and home use.",
  "specs": ["16GB RAM", "512GB SSD"],
  "services": ["OS setup", "Data migration"]
}
```

Login payload:

```json
{
  "name": "Customer Name",
  "email": "customer@example.com",
  "provider": "local"
}
```

Google login payloads must include the Google Identity Services credential:

```json
{
  "name": "Customer Name",
  "email": "customer@example.com",
  "provider": "google",
  "idToken": "GOOGLE_ID_TOKEN"
}
```

The backend verifies Google ID tokens with Google's Go verifier. Google login returns
`401 google client id is not configured` until `GOOGLE_CLIENT_ID` is set.

Create cart payload (the session id is a private random value of 16–200 characters; send it as
`X-Cart-Session` on every later request for that cart):

```json
{
  "sessionId": "mms-4f6c1d2e-8a1b-4c3d-9e2f-0a1b2c3d4e5f"
}
```

Add cart item payload:

```json
{
  "productId": "lap-student-pro",
  "quantity": 1
}
```

Update cart item payload:

```json
{
  "quantity": 2
}
```

Create order payload (`paymentMethod`: `pay_later`, `upi`, `card_terminal`, or `razorpay` when
online payment is configured). Send a random `Idempotency-Key` header per checkout attempt; a repeat
with the same key returns the first order with HTTP 200 instead of creating another:

```json
{
  "customerName": "Customer Name",
  "customerEmail": "customer@example.com",
  "paymentMethod": "pay_later",
  "items": [
    {
      "productId": "lap-student-pro",
      "quantity": 1
    }
  ]
}
```

Update payment details payload:

```json
{
  "paymentProvider": "Razorpay",
  "paymentReference": "PAY-1001",
  "transactionId": "TXN-1001",
  "settlementNotes": "Awaiting settlement"
}
```

Update fulfillment details payload:

```json
{
  "invoiceNumber": "INV-1001",
  "trackingId": "SHIP-1001",
  "serialNumbers": "SN123, SN124",
  "assignedStaff": "Store Staff",
  "fulfillmentNotes": "Packed and ready for dispatch"
}
```

Create service request payload:

```json
{
  "customerName": "Customer Name",
  "customerEmail": "customer@example.com",
  "productId": "lap-student-pro",
  "categoryId": "laptops",
  "issueSummary": "Laptop needs service support"
}
```

Razorpay verification payload (sent by the storefront after Razorpay Checkout succeeds):

```json
{
  "orderId": 12,
  "razorpayOrderId": "order_ABC123",
  "razorpayPaymentId": "pay_XYZ789",
  "razorpaySignature": "hex HMAC from Razorpay Checkout"
}
```

## Optional Docker database

If Docker is installed, start PostgreSQL with:

```powershell
docker compose up -d postgres
```

This creates the database expected by `.env.example`. The API automatically creates the current tables and seed products when it starts.

## Local install notes

For a direct PostgreSQL install without Docker, install PostgreSQL 18 and keep the project credentials aligned with:

```text
Host: localhost
Port: 5432
Database: mms_commerce
User: postgres
Password: postgres
```

The app only requires PostgreSQL and `psql`; Docker is optional.

## Next backend tasks

- Configure a real Google OAuth Web Client ID (`GOOGLE_CLIENT_ID`) and test staff sign-in.
- Test Razorpay checkout and refunds with your test keys on a public staging URL (webhooks).
- Email verification (OTP) for the quick name/email login.
- Customer notifications (order, payment, refund and service status) by email and/or WhatsApp.
