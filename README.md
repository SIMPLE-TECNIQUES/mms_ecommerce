# mms_ecommerce
An ecommerce platform build to sell  laptops of all kind including new laptops and refurbished laptops along with electronic items that include printers , hardwares related to latops and printers . Our main goal to reach 1 crore  per year in revenue . 

## Local MMS setup

The Angular shop, Admin and Business Tracker are in storefront-angular. The Go API and PostgreSQL migrations are in backend-api.

On Windows with Go and PostgreSQL installed, check the PostgreSQL paths in start-mms.cmd. In PowerShell set the owner address before starting the API.

    $env:ADMIN_EMAILS = 'owner@example.com'
    .\start-mms.cmd

Replace the example address with your own verified Google account. Run start-storefront.cmd in a separate terminal. Open http://localhost:4200 and use Google sign-in before visiting /admin or /business. The local launcher disables shared admin tokens. The database defaults are for local development only.

The docs folder contains historical project notes. Use the application READMEs and launcher for current access settings.
