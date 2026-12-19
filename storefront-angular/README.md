# MMS Electronics Storefront (Angular)

Customer storefront, service desk and staff admin for MMS Electronics. It talks to the Go API in
`../backend-api` and falls back to bundled demo products when the API is unreachable.

## Run locally

```powershell
pnpm install --frozen-lockfile
pnpm start --host 127.0.0.1
```

Open http://127.0.0.1:4200/ (http://localhost:4200/ is also allowed by the API's default CORS
settings). If `pnpm` is not on PATH, the bundled runtime used earlier on this machine works too:

```powershell
& 'C:\Users\User\.cache\codex-runtimes\codex-primary-runtime\dependencies\bin\fallback\pnpm.cmd' start --host 127.0.0.1
```

## Environment settings (src/index.html)

| Meta tag | Purpose |
|---|---|
| `google-signin-client_id` | Google OAuth Web Client ID; same value as the API's `GOOGLE_CLIENT_ID` |
| `mms-api-base-url` | API origin. Empty = `http://127.0.0.1:8080`. Use `/` when the API is proxied on the same domain |
| `mms-site-origin` | Public site origin for canonical URLs and structured data |

When the production domain changes, also update the absolute URLs in `public/robots.txt`,
`public/sitemap.xml`, `public/llms.txt`, the JSON-LD block in `src/index.html` and
`deploy/nginx.conf.example`.

## Staff access

Staff sign in with Google. Accounts listed in the API's `ADMIN_EMAILS` / `STAFF_EMAILS` get the
`admin` / `staff` role, and admins can change roles in **Admin → Users**. The admin page sends the
signed-in session automatically. The local launcher limits access to configured Google accounts.

## Customer features

- `/products/{id}`: product detail page with photo, price, stock, highlights, setup services and
  its own title, canonical URL and Product JSON-LD.
- `/account`: a customer's orders and service requests (shown after Google sign-in).
- Checkout offers **Pay online now** (Razorpay) when the API has Razorpay keys. Each checkout sends
  an `Idempotency-Key`, so double clicks or retries never create a second order.
- The cart is saved on the server and restored after a page reload.
- Admin → Orders → **Refund…** refunds online (Razorpay) payments in full or in part and shows each
  refund's status. Only admins can refund; staff can see the history.

The app runs without zone.js. Page state that changes in HTTP callbacks must be a `signal()` (or
call `ChangeDetectorRef.markForCheck()`, as the admin page does through `track()`); plain fields set
in a callback do not refresh the page.

## Build (with prerendering)

Start the API first (`start-mms.cmd`), then:

```powershell
pnpm install          # once, after pulling this change (adds @angular/ssr and @angular/platform-server)
pnpm build
```

The build prerenders the home page, `/services` and every product page into full HTML by reading
the live catalogue from the API, so search engines and AI crawlers see the content without running
JavaScript. The output says `Prerendered N static routes` (2 + the number of products).

- API somewhere else during the build? Set `MMS_PRERENDER_API_URL` first, for example
  `$env:MMS_PRERENDER_API_URL = 'https://api.example.com'`.
- API not running? The build still succeeds with a warning: home and services are prerendered
  without products, and product pages render in the browser.
- Rebuild after adding products or changing prices so the HTML stays current. Visitors always see
  live prices and stock: the page reloads the catalogue from the API as soon as it opens.
- `/cart`, `/account` and `/admin` are never prerendered (browser-only, `index.csr.html`).

Output: `dist/storefront-angular/browser`, with `index.html`, `services/index.html`,
`products/<id>/index.html` and `index.csr.html`. Serve real files first and fall back to
`index.csr.html` for every other route (`public/_redirects` for Netlify/Cloudflare Pages, or
`deploy/nginx.conf.example`). Do not fall back to `index.html` any more: that is now the
prerendered home page.

`pnpm start` (the dev server) does not prerender; it works exactly as before.

Code that touches `window`, `document`, `localStorage` or `sessionStorage` must cope with running
in Node.js during the build: use `browserLocal` / `browserSession` / `IS_BROWSER` from
`src/app/platform.ts`, and get the API address with `inject(API_BASE_URL)`.

## SEO / GEO files

- `public/robots.txt`: blocks `/cart`, `/account` and `/admin` for every crawler group, allows AI
  search crawlers, and lists both sitemaps.
- `public/sitemap.xml`: static indexable routes (home, services). Product pages and photos are in
  the API's `/api/sitemap-products.xml`.
- `public/llms.txt`: store, category and service summary for AI answer engines.
- `public/_headers`: security headers and noindex rules for hosts that read this file. HSTS is
  prepared but commented out until the whole site is verified on HTTPS.
- `src/app/seo.service.ts`: per-route and per-product titles, canonical URLs, og:image, noindex for
  cart/account/admin, and JSON-LD (Product + Offer per product page, product and service catalogues).
- `src/index.html`: static metadata, baseline JSON-LD and a `<noscript>` summary.
- Prerendering (`src/app/app.routes.server.ts`): home, services and product pages are delivered as
  full HTML with their titles, canonical URLs and JSON-LD already in place.
