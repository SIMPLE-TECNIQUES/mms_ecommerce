# MMS platform documentation

Prepared from the local source on 20 October 2026.

- [Complete technical documentation](TECHNICAL_DOCUMENTATION.md): features, architecture, code concepts, database design, every API endpoint, workflows, setup and current limitations.
- [Clickable source code map](SOURCE_CODE_MAP.md): direct links to frontend, backend, database and prototype files.
- [Verification record](VERIFICATION.md): source-link checks, build/test results and verification boundaries.

Application root: `F:\MMS\mms project`.

## Local startup

Run these commands in separate PowerShell windows. The launchers resolve their own directory.

    & 'F:\MMS\mms project\start-mms.cmd'
    & 'F:\MMS\mms project\start-storefront.cmd'

Open [the storefront](http://localhost:4200/) and check [API health](http://127.0.0.1:8080/healthz).
Use `restart-storefront.cmd` in this folder to restart Angular.
The existing PostgreSQL cluster stays in `D:\pgsql\data` on port 5432.
