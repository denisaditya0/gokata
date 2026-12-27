# gokata.yml Usage Examples

**Source**: `config/config.go` (fields) and `examples/config-example.yml` (annotated sample)

---

## Pattern 1: Minimal Configuration

```yaml
# Empty gokata.yml - all defaults apply
```

**What this does**:
- `timeout: "30s"`, retry backoff `250ms`-`5s` with jitter `0.2`
- `http_log: true`, `max_body_bytes` capped at 10 MiB
- No cookie jar (`cookies: false`), no proxy, no TLS material
- `BASE_URL` environment variable overrides `base_url` when set

---

## Pattern 2: Single Service

```yaml
suite: api-tests
base_url: https://api.example.com
timeout: "30s"
```

**Use case**: One API under test; requests use `base_url`.

---

## Pattern 3: Multi-Service

```yaml
suite: full-stack-tests
base_url: https://api.example.com

service_base_urls:
  auth: https://auth.example.com
  payment: https://payment.example.com
```

**Use case**: Scenarios address services by name; `service_base_urls[service]`
wins over `base_url` for that service.

---

## Pattern 4: Service Hosts with Failover Priority

```yaml
service_hosts:
  - name: billing-api
    base_url: https://billing-primary.example.com
    timeout: 30s
    priority: 1
  - name: billing-api
    base_url: https://billing-backup.example.com
    timeout: 30s
    priority: 2
```

**Use case**: Entries sharing a name form a host group; lower `priority` wins.

---

## Pattern 5: Retries

```yaml
suite: flaky-tests
base_url: https://api.example.com

retry: 3
retry_base: 100ms
retry_max_delay: 5s
retry_jitter: 0.2
timeout: "30s"
```

**Use case**: Retry idempotent requests on 429, 5xx and transport errors.

---

## Pattern 6: TLS / Mutual TLS

```yaml
suite: secure-api-tests
base_url: https://api.example.com

tls:
  ca_file: ./certs/ca.pem
  cert_file: ./certs/client.pem
  key_file: ./certs/client.key
  insecure_skip_verify: false
```

**Use case**: Private CA verification and client certificates. File paths
resolve relative to the config file's directory; `cert_file` and `key_file`
must be set together.

---

## Pattern 7: Corporate Proxy

```yaml
suite: internal-api-tests
base_url: https://api.example.com

proxy: http://proxy.example.com:8080
```

**Use case**: Route requests through a proxy. Accepted schemes are `http`,
`https`, `socks5` and `socks5h`; leaving it unset keeps the environment proxy
and `NO_PROXY` behavior.

---

## Pattern 8: Label Validation

```yaml
labels:
  priority:
    enum: ["critical", "high", "medium", "low"]
  team:
    pattern: "^[a-z]{2,10}-[a-z0-9]{3,10}$"
```

**Use case**: Declare label namespaces and allowed values; `gokata lint`
validates scenario labels against them.

---

## Pattern 9: Database Connections

```yaml
database:
  billing:
    driver: postgres
    dsn: ${BILLING_DSN}
    max_open_conns: 10
    max_idle_conns: 5
    conn_max_lifetime: 30m
    conn_max_idle_time: 5m
    ping_timeout: 3s
  orders:
    driver: mysql
    dsn: ${ORDERS_DSN}
```

**Use case**: Named SQL connections consumed by `dbx` keywords. `driver` and
`dsn` are required; `dsn` supports `${VAR}` interpolation.

---

## Pattern 10: HTTP Transport Tuning

```yaml
http_transport:
  max_idle_conns: 100
  idle_conn_timeout: 90s
  tls_handshake_timeout: 10s
  expect_continue_timeout: 1s
  max_idle_conns_per_host: 10
```

**Use case**: Tune the shared HTTP transport for high-throughput suites.

---

## Pattern 11: Ownership Switches

```yaml
events:
  owner: runner      # runner | hooks
data:
  source: auto       # auto | hooks
authoring:
  source: yaml       # yaml | go
```

**Use case**: Switch suite-boundary ownership, fixture loading and scenario
authoring between framework defaults and client hooks / Go-authored suites.

---

## Pattern 12: Extension Points

```yaml
extra:
  environment: production

plugins:
  custom_plugin:
    enabled: true
    option: value
```

**Use case**: Client-specific data that the framework carries without owning.

---

## Validate the File

```bash
gokata lint   # loads gokata.yml and validates the suite together
```

`gokata lint` rejects unknown keys (typos fail loudly) and bad values such as
negative retries, invalid URLs, missing `database.<name>.driver`/`dsn`, or
uncompilable label patterns.
