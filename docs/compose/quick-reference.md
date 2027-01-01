# compose.yml Quick Reference

| Service | Build target | Port | Role |
| --- | --- | --- | --- |
| `gokata` | `gokata` | 8080 | Runner + REST API (`/v1/runs`, `/v1/suite`, `/v1/queue`, `/metrics`, `/healthz`) |
| `web` | `web` | 8081 | TestOps-style console, proxies to the API |

| Volume | Mount point | Contents |
| --- | --- | --- |
| `data` | `/var/lib/gokata` | Mirror, checkouts, build cache, default run store (`/var/lib/gokata/reports`) |
| `${SUITE_DIR:-./suite}` | `/suite` | Writable bind mount of the client checkout |

| Environment | Default | Purpose |
| --- | --- | --- |
| `SUITE_DIR` | `./suite` | Client checkout mounted at `/suite` |
| `GOKATA_AUTH_USER` / `GOKATA_AUTH_PASSWORD` | (empty) | Basic auth on the API; both or neither |
| `GOKATA_AUTH_PASSWORD_FILE` | (unset) | Reads the password from a mounted file |

| Flag/extra | Default | Purpose |
| --- | --- | --- |
| `GOKATA_AUTH_*` | unset | Set both or none; half-configured is a boot error |

| Behaviour | Value |
| --- | --- |
| `init` | true (reaps suite subprocesses) |
| `security_opt` | `no-new-privileges:true` |
| `cap_drop` | ALL |
| `restart` | `unless-stopped` |
| Ports | Bind to `127.0.0.1` by default; TLS goes in front |

Auth is optional but requires both username and password. Ports loopback by
default; put a TLS-terminating reverse proxy in front for remote access.