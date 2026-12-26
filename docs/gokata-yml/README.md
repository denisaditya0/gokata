# gokata.yml Documentation

Documentation for gokata test runner configuration file.

---

## 📖 Navigation

- **[Index](index.md)** - Overview and quick start
- **[Quick Reference](quick-reference.md)** - One-page field reference
- **[Usage Examples](usage-examples.md)** - 11 common configuration patterns
- **[Complete Reference](complete-reference.md)** - Detailed field documentation

---

## 🚀 Quick Start

### Minimal Configuration

```yaml
# gokata.yml - Empty file uses all defaults
```

### Basic HTTP Test

```yaml
suite: "api-tests"
base_url: https://api.example.com
timeout: "30s"
```

### Multiple Environments

```yaml
http:
  base_url: ${BASE_URL:-https://api.example.com}
  timeout: "30s"

env:
  DB_HOST: ${DB_HOST:-localhost}
  DB_PASSWORD: ${DB_PASSWORD}
```

Run with different environments:
```bash
# Dev
BASE_URL=https://dev-api.example.com \
DB_HOST=dev-db.example.com \
gokata run suite.yaml
```

---

## 🎯 Use Cases

| Use Case | Documentation |
|----------|---------------|
| Single API test | [Usage Examples](usage-examples.md#pattern-2-single-service-test) |
| Multi-service test | [Usage Examples](usage-examples.md#pattern-3-multi-service-testing) |
| Multiple environments | [Usage Examples](usage-examples.md#pattern-4-multiple-environments) |
| Flaky APIs | [Usage Examples](usage-examples.md#pattern-5-retry-configuration) |
| Mutual TLS | [Usage Examples](usage-examples.md#pattern-6-tls-configuration-enterprise) |
| Corporate proxy | [Usage Examples](usage-examples.md#pattern-7-proxy-configuration) |
| Label validation | [Usage Examples](usage-examples.md#pattern-8-label-validation) |
| Consumer-managed env | [Usage Examples](usage-examples.md#pattern-9-consumer-managed-environment) |
| Public runner | [Usage Examples](usage-examples.md#pattern-10-public-runner-enterprise) |

---

## ⚙️ Configuration Fields

### Core HTTP Client

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `suite` | string | inferred | Test suite name |
| `base_url` | string | BASE_URL env var | Base URL for requests |
| `timeout` | string | `"30s"` | Request timeout |
| `retry` | integer | `0` | Retry attempts |
| `http_log` | bool | `true` | Enable HTTP logging |

**See full [Quick Reference](quick-reference.md)**

---

## 🛠️ Commands

```bash
# Validate configuration
gokata validate gokata.yml

# Run tests
gokata run suite.yaml

# Check defaults
gokata run suite.yaml 2>&1 | grep "gokata.yml"
```

---

## 🔗 Related Files

- **Config Implementation**: [`config/config.go`](../../config/config.go)
- **HTTP Client**: [`httpx/config.go`](../../httpx/config.go)
- **Examples**: [`../../examples/`](../../examples/)

---

## 📝 Auto-Generated

This documentation is based on the source code in `config/config.go`.

To regenerate:
```bash
# Update docs/gokata-yml/ from config/config.go
```

---