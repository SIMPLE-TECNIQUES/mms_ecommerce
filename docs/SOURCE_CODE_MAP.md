# Source code quick navigation

Workspace: `F:\MMS\mms project`  
Reviewed: 20 October 2026

Read [TECHNICAL_DOCUMENTATION.md](TECHNICAL_DOCUMENTATION.md) for the full feature, architecture, API, database and implementation guide. These links open the main editable files directly.

## Angular application

Root: `F:\MMS\mms project\storefront-angular`

| Area | Source |
|---|---|
| Browser entry | [main.ts](<F:/MMS/mms project/storefront-angular/src/main.ts>) |
| Initial HTML and Google client ID | [index.html](<F:/MMS/mms project/storefront-angular/src/index.html>) |
| Dependency providers | [app.config.ts](<F:/MMS/mms project/storefront-angular/src/app/app.config.ts>) |
| URL routes | [app.routes.ts](<F:/MMS/mms project/storefront-angular/src/app/app.routes.ts>) |
| Shared state, models, filters, catalogue, cart and API requests | [commerce-state.service.ts](<F:/MMS/mms project/storefront-angular/src/app/commerce-state.service.ts>) |
| Local/Google login and browser profile | [auth.service.ts](<F:/MMS/mms project/storefront-angular/src/app/auth.service.ts>) |
| Header, profile, popup and avatar behavior | [app.ts](<F:/MMS/mms project/storefront-angular/src/app/app.ts>), [app.html](<F:/MMS/mms project/storefront-angular/src/app/app.html>) |
| Shared application styling | [app.css](<F:/MMS/mms project/storefront-angular/src/app/app.css>), [styles.css](<F:/MMS/mms project/storefront-angular/src/styles.css>) |
| Home/catalogue UI | [home.page.ts](<F:/MMS/mms project/storefront-angular/src/app/home.page.ts>), [home.page.html](<F:/MMS/mms project/storefront-angular/src/app/home.page.html>) |
| Cart and checkout | [cart.page.ts](<F:/MMS/mms project/storefront-angular/src/app/cart.page.ts>), [cart.page.html](<F:/MMS/mms project/storefront-angular/src/app/cart.page.html>) |
| Service requests | [services.page.ts](<F:/MMS/mms project/storefront-angular/src/app/services.page.ts>), [services.page.html](<F:/MMS/mms project/storefront-angular/src/app/services.page.html>) |
| Admin dashboard and forms | [admin.page.ts](<F:/MMS/mms project/storefront-angular/src/app/admin.page.ts>), [admin.page.html](<F:/MMS/mms project/storefront-angular/src/app/admin.page.html>) |
| Route metadata and SEO checklist | [seo.service.ts](<F:/MMS/mms project/storefront-angular/src/app/seo.service.ts>) |
| Avatar photo | [mms-avatar.jpeg](<F:/MMS/mms project/storefront-angular/public/assets/mms-avatar.jpeg>) |
| Crawl rules | [robots.txt](<F:/MMS/mms project/storefront-angular/public/robots.txt>) |
| Sitemap | [sitemap.xml](<F:/MMS/mms project/storefront-angular/public/sitemap.xml>) |
| AI-oriented summary | [llms.txt](<F:/MMS/mms project/storefront-angular/public/llms.txt>) |
| Static hosting headers | [_headers](<F:/MMS/mms project/storefront-angular/public/_headers>) |
| Dependencies and scripts | [package.json](<F:/MMS/mms project/storefront-angular/package.json>) |
| Build/serve settings and budgets | [angular.json](<F:/MMS/mms project/storefront-angular/angular.json>) |

## Go backend and database

Root: `F:\MMS\mms project\backend-api`

| Area | Source |
|---|---|
| Server startup and environment defaults | [main.go](<F:/MMS/mms project/backend-api/cmd/api/main.go>) |
| HTTP routes, validation, auth and middleware | [server.go](<F:/MMS/mms project/backend-api/internal/httpapi/server.go>) |
| HTTP handler tests and fake Store | [server_test.go](<F:/MMS/mms project/backend-api/internal/httpapi/server_test.go>) |
| JSON request/response models | [models.go](<F:/MMS/mms project/backend-api/internal/store/models.go>) |
| SQL access, carts, orders and inventory | [postgres.go](<F:/MMS/mms project/backend-api/internal/store/postgres.go>) |
| Connection pool | [database.go](<F:/MMS/mms project/backend-api/internal/database/database.go>) |
| Embedded startup migration | [migrate.go](<F:/MMS/mms project/backend-api/internal/database/migrate.go>) |
| Actual schema file | [001_initial.sql](<F:/MMS/mms project/backend-api/internal/database/migrations/001_initial.sql>) |
| Demo categories/products and stock upserts | [seed.go](<F:/MMS/mms project/backend-api/internal/database/seed.go>) |
| Optional database container | [docker-compose.yml](<F:/MMS/mms project/backend-api/docker-compose.yml>) |
| Environment examples | [.env.example](<F:/MMS/mms project/backend-api/.env.example>) |
| Go version and dependencies | [go.mod](<F:/MMS/mms project/backend-api/go.mod>) |

## Earlier static prototype

Root: `F:\MMS\mms project\ecommerce-display`

- [index.html](<F:/MMS/mms project/ecommerce-display/index.html>) — prototype markup.
- [app.js](<F:/MMS/mms project/ecommerce-display/app.js>) — prototype data and interactions.
- [styles.css](<F:/MMS/mms project/ecommerce-display/styles.css>) — prototype styling.

The prototype is separate from the main Angular application. Change the Angular files for the platform currently under development.
