# compose.yml

Documentation for the `deploy/compose.yml` runner deployment stack.

This page is hand-maintained alongside `deploy/compose.yml`; update both
together when the deployment surface changes.

## Pages

| Page | Contents |
| --- | --- |
| [Quick reference](quick-reference.md) | One-page service / volume / env table |
| [Complete reference](complete-reference.md) | Per-field detail |
| [Usage examples](usage-examples.md) | Common deployment patterns |

## Minimal deployment

```bash
export SUITE_DIR=/abs/path/to/client-suite
docker compose -f deploy/compose.yml up -d --build --wait
curl http://127.0.0.1:8080/v1/suite
# web console: http://127.0.0.1:8081/
```

An empty `SUITE_DIR` defaults to `./suite`. No pre-built binary is needed:
the runner builds each suite from a git SHA inside its own workspace cache.

## Verify

```bash
docker build --target gokata -t gokata:local .
docker build --target web -t gokata-web:local .
docker compose -f deploy/compose.yml config
bash scripts/smoke-container.sh
```

Images are not published to a registry; build them locally or in CI.