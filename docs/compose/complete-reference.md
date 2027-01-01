# compose.yml Complete Reference

Two images are built from the same Dockerfile: `gokata` (runner + REST API on
8080) and `web` (console on 8081). `web` waits for a healthy API before
starting. Both drop all Linux capabilities, set `no-new-privileges`, and run an
init process so the runner's suite subprocesses are reaped cleanly.

Both binaries expose an unauthenticated `GET /healthz` returning `200 ok`.
compose wires that into healthchecks.

## Services

### gokata

- Build target `gokata` from `..`.
- Port `127.0.0.1:8080:8080`.
- Volumes:
  - `${SUITE_DIR:-./suite}:/suite:rw` — writable client checkout. Client
    `gokata.yml` files commonly point sqlite at `reports/demo.db`, and
    YAML-authoritative suites write back to `scenarios/`.
  - `data:/var/lib/gokata` — named volume for mirror, worktrees, build cache,
    and the default run store.
- Environment: `GOKATA_AUTH_USER`, `GOKATA_AUTH_PASSWORD`,
  `GOKATA_AUTH_PASSWORD_FILE` (both password vars optional).
- Healthcheck: `wget` the API `/healthz` every 10s, 5s timeout, 5 retries,
  5s start period.
- `init: true`, `security_opt: no-new-privileges:true`, `cap_drop: [ALL]`,
  `restart: unless-stopped`.

The runner image marks `/suite` as a git `safe.directory`, so a host bind mount
owned by another UID works without changing ownership. On native Linux Docker
the container runs as UID `10001`; make sure the mounted checkout is writable
by that UID (or chown it) so a client sqlite DSN under `reports/` can be opened.

### web

- Build target `web` from `..`.
- Port `127.0.0.1:8081:8081`.
- Command: `["--addr", ":8081", "--api", "http://gokata:8080"]`.
- Depends on `gokata` being healthy.
- Same hardening: `init: true`, `no-new-privileges`, `cap_drop: ALL`,
  `restart: unless-stopped`.
- Healthcheck: `wget` the console `/healthz`.

The console forwards the browser's `Authorization` header and never stores
credentials. For remote access, put a TLS-terminating reverse proxy in front
of both services.

## Volumes and persistence

- The `data` volume holds the mirror, worktrees, build cache, and default run
  store. Bind `SUITE_DIR` to a real client checkout; that directory is
  writable so client sqlite DSNs and scenario write-back work.
- If you need a read-only checkout, configure the client store with an absolute
  `/var/lib/gokata/reports` path (under the `data` volume) instead.
- Scenario write-back from the web console works with the default writable
  mount.

## Auth

- Basic auth is optional. Set both `GOKATA_AUTH_USER` and
  `GOKATA_AUTH_PASSWORD`; `GOKATA_AUTH_PASSWORD_FILE` is forwarded by compose
  and must point to a mounted file. A half-configured setup is an error.
- The web console forwards the browser's `Authorization` header and never
  stores credentials.
- Ports bind to loopback by default. For remote access, put a TLS-terminating
  reverse proxy in front of both services.