# gokata.yml Quick Reference

**Purpose**: One-page reference for all configuration fields

---

## HTTP Client

```yaml
http:
  base_url: "https://api.example.com"    # Base URL (uses BASE_URL env var)
  timeout: "30s"                         # Request timeout
  retry: 3                               # Retry attempts (default: 0)
  retry_base: "100ms"                    # Base retry delay
  retry_max_delay: "1s"                  # Max retry delay
  retry_jitter: 0.1                      # Random jitter (0.0-1.1)
  http_log: true                         # Enable HTTP logging
  max_body_bytes: 1024000                # Max response size
  cookies: true                          # Enable cookies
  proxy: "http://proxy.com:8080"         # Proxy URL
```

---

## TLS Configuration

```yaml
tls:
  ca_file: "/path/to/ca.crt"             # CA certificate
  cert_file: "/path/to/client.crt"       # Client cert (with key_file)
  key_file: "/path/to/client.key"        # Client key (with cert_file)
  insecure_skip_verify: false            # Skip TLS verification
```

---

## Services

```yaml
service_base_urls:
  auth: https://auth.example.com
  api: https://api.example.com
  payment: https://payment.example.com
```

---

## Labels

```yaml
labels:
  priority:
    enum: ["critical", "high", "medium", "low"]
  environment:
    enum: ["dev", "staging", "prod"]
  team:
    pattern: "^[a-z]{2,10}-[a-z0-9]{3,10}$"
```

---

## Events

```yaml
events:
  owner: "runner"  # runner | hooks
```

---

## Data

```yaml
data:
  source: "auto"   # auto | hooks
```

---

## Authoring

```yaml
authoring:
  source: "yaml"   # yaml | go
```

---

## Environment Variables

```yaml
env:
  DB_HOST: ${DB_HOST:-localhost}
  DB_PORT: ${DB_PORT:-5432}
  DB_USER: ${DB_USER:-postgres}
  DB_PASSWORD: ${DB_PASSWORD}
  API_KEY: ${API_KEY}
```

---

## Auto-Detection Summary

| Field | Auto-Detection | Default |
|-------|----------------|---------|
| `suite` | Inferred from filename | `"default"` |
| `base_url` | `BASE_URL` env var | - |
| `timeout` | Hardcoded | `"30s"` |
| `data.source` | Hardcoded | `"auto"` |
| `events.owner` | Hardcoded | `"runner"` |
| `authoring.source` | Hardcoded | `"yaml"` |

---

## Validation Rules

- `timeout`, `retry_base`, `retry_max_delay`: Positive duration
- `base_url`: Absolute HTTP(S) URL
- `proxy`: Absolute proxy URL
- `tls.cert_file` + `tls.key_file`: Must be set together
- `labels.<namespace>`: Valid enum or regex pattern