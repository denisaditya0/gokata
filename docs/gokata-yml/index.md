# gokata.yml Configuration

**Source**: `config/config.go` | **Type**: YAML Configuration | **Format**: Configuration File

---

## Overview

`gokata.yml` defines runtime settings and HTTP client configuration for the gokata test runner.

```yaml
# gokata.yml
suite: "api-tests"
base_url: https://api.example.com
timeout: "30s"
```

---

## Key Concepts

### Auto-Detection

| Field | Auto-Detection | Default |
|-------|----------------|---------|
| `suite` | Inferred from filename | `"default"` |
| `base_url` | Uses `BASE_URL` env var | - |
| `timeout` | Hardcoded | `"30s"` |

### Environment Variables

```yaml
# Interpolation with defaults
base_url: ${BASE_URL:-https://api.example.com}
DB_PASSWORD: ${DB_PASSWORD}  # Required
```

### Label Validation

```yaml
labels:
  priority:
    enum: ["critical", "high", "medium", "low"]
  environment:
    enum: ["dev", "staging", "prod"]
```

---

## Quick Start

### Minimal Configuration

```yaml
# Empty file - all defaults apply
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

# Staging
BASE_URL=https://staging-api.example.com \
DB_HOST=staging-db.example.com \
gokata run suite.yaml
```

---

## Table of Contents

- [Quick Reference](./quick-reference.md)
- [Usage Examples](./usage-examples.md)
- [Complete Reference](./complete-reference.md)

---

## Commands

Validate configuration:
```bash
gokata validate gokata.yml
```

Run tests:
```bash
gokata run suite.yaml
```

Check defaults:
```bash
gokata run suite.yaml 2>&1 | grep "gokata.yml"
```