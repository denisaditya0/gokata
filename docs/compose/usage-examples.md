# compose.yml Usage Examples

**Source**: `deploy/compose.yml` and `docs/deployment.md`

---

## Pattern 1: Mounted client suite (default)

```yaml
services:
  gokata:
    volumes:
      - ${SUITE_DIR:-./suite}:/suite:rw
```

The runner reads scenarios and steps from the checkout, then builds each suite
binary from a git SHA inside its own workspace cache.

```bash
export SUITE_DIR=/abs/path/to/client-suite
docker compose -f deploy/compose.yml up -d --build --wait
curl http://127.0.0.1:8080/v1/suite
# web console: http://127.0.0.1:8081/
```

Trigger a run with a commit SHA reachable from a branch in the mounted repo:

```bash
curl -X POST http://127.0.0.1:8080/v1/runs \
  -H 'Content-Type: application/json' \
  -d '{"ref":"main","mode":"scan"}'
```

The first run fetches the commit and compiles the suite; later runs reuse the
cache. No pre-built `--binary` is needed.

---

## Pattern 2: Remote repository

```yaml
services:
  gokata:
    command:
      - serve
      - --addr
      - :8080
      - --repo
      - git@github.com:org/client-suite.git
      - --workspace
      - /var/lib/gokata/workspace
      - --store
      - /var/lib/gokata/reports
```

Mount a passphrase-less deploy key at `/var/lib/gokata/.ssh/id_ed25519` and a
pre-populated `known_hosts` beside it (or forward an SSH agent socket). Never
put credentials in the URL. The suite model is loaded once at startup from
local files if present; a remote-only repository shows empty scenario pages
while runs still execute checkout code.

---

## Pattern 3: Several repositories

```yaml
# projects.yml - server-side, strict: an unknown key fails at boot
projects:
  core:
    repo: git@github.com:org/suite-core.git
    suite_pkg: ./tests/scenarios
    auth:
      ssh_key_file: /run/secrets/core_deploy_key
  billing:
    repo: https://git.example.com/org/suite-billing.git
    branch: main
    suite_pkg: ./services/billing/tests
    auth:
      token_file: /run/secrets/billing_token
```

```yaml
services:
  gokata:
    command:
      - serve
      - --projects
      - /run/gokata/projects.yml
      - --workspace
      - /var/lib/gokata/workspace
      - --store
      - /var/lib/gokata/reports
```

Each project needs its own credential. One store holds every project's runs;
filter reads with `?project=` and `?ref=`. Scenario write-back from the web
console stays server-local with `--projects`.

---

## Pattern 4: Pre-built binary

```bash
docker run --rm -p 127.0.0.1:8080:8080 \
  -v /abs/suite:/suite:rw -v gokata-data:/var/lib/gokata gokata:local \
  serve --addr :8080 --binary /suite/suite.test \
  --scenarios /suite/scenarios --store /var/lib/gokata/reports
```

The `--binary` path stays available for pre-built suites; `--repo` and
`--binary` are mutually exclusive.

---

## Pattern 5: Basic auth

```bash
GOKATA_AUTH_USER=admin GOKATA_AUTH_PASSWORD=secret \
  docker compose -f deploy/compose.yml up -d
```

Or mount the password as a file:

```yaml
environment:
  GOKATA_AUTH_USER: admin
  GOKATA_AUTH_PASSWORD_FILE: /run/secrets/gokata_password
volumes:
  - ./gokata_password:/run/secrets/gokata_password:ro
```

Both or neither: a half-configured setup (one of user/password set) is a boot
error. The web console forwards the browser's `Authorization` header and never
stores credentials. Ports bind to loopback by default; put a TLS-terminating
reverse proxy in front for remote access.

---

## Pattern 6: Retention and pruning

Serve retention keeps the store bounded:

```bash
serve --retain-runs 200 --retain-age 720h
```

Both default to `0` (no limit). Workspace checkouts and builds are pruned
separately while the server is idle:

```bash
gokata prune --workspace /var/lib/gokata/workspace --older-than 168h --dry-run
gokata prune --workspace /var/lib/gokata/workspace --older-than 168h
```

It removes `checkouts/<repo>/<sha>` and `bin/<repo>/<sha>/<hash>` entries older
than the age and keeps every mirror. A pruned checkout is refetched and rebuilt
on the next run. Reuse bumps the entry's mtime, so a live run's entry never
looks old. Run prune from a cron with a generous age.

---

## Pattern 7: Gate

```bash
gokata run --binary ./suite.test --store /var/lib/gokata/reports
gokata gate --store /var/lib/gokata/reports \
  --min-pass-rate 0.95 --max-failures 0 --max-flakes 0
```

`gokata gate` exits `3` on a policy violation and `1` on a broken suite, so CI
can tell them apart. Checks are opt-in: `--min-pass-rate`, `--max-failures`,
`--max-flakes`, and `--require-pass` (on by default). `--json` prints the
verdict for machines.