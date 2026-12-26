# gokata.yml Usage Examples

**Source**: Based on config/config.go fields

---

## Pattern 1: Minimal Configuration

```yaml
# gokata.yml - Empty file
```

**What this does**:
- Uses `timeout: "30s"` (hardcoded default)
- Uses `BASE_URL` env var for base_url
- Enables HTTP logging
- Sets max body to 1MB
- Uses `data.source: "auto"`
- Uses `events.owner: "runner"`

---

## Pattern 2: Single Service Test

```yaml
suite: "api-tests"
base_url: https://api.example.com
timeout: "30s"
```

**Use case**: Testing a single API endpoint

**Commands**:
```bash
gokata run suite.yaml
```

---

## Pattern 3: Multi-Service Testing

```yaml
suite: "full-stack-tests"
base_url: https://api.example.com

service_base_urls:
  auth: https://auth.example.com
  api: https://api.example.com
  payment: https://payment.example.com

timeout: "30s"
```

**Use case**: Testing multiple microservices

---

## Pattern 4: Multiple Environments

```yaml
# gokata.yml
http:
  base_url: ${BASE_URL:-https://api.example.com}
  timeout: "30s"

env:
  DB_HOST: ${DB_HOST:-localhost}
  DB_PORT: ${DB_PORT:-5432}
  DB_USER: ${DB_USER:-postgres}
  DB_PASSWORD: ${DB_PASSWORD}
  DEBUG: ${DEBUG:-false}
  LOG_LEVEL: ${LOG_LEVEL:-info}
```

**Usage**:
```bash
# Dev environment
BASE_URL=https://dev-api.example.com \
DB_HOST=dev-db.example.com \
DB_PASSWORD=dev-pass \
gokata run suite.yaml

# Staging environment
BASE_URL=https://staging-api.example.com \
DB_HOST=staging-db.example.com \
DB_PASSWORD=staging-pass \
gokata run suite.yaml

# Production environment
BASE_URL=https://api.example.com \
DB_HOST=prod-db.example.com \
DB_PASSWORD=prod-pass \
gokata run suite.yaml
```

---

## Pattern 5: Retry Configuration

```yaml
suite: "flaky-tests"
base_url: https://api.example.com

retry: 3
retry_base: "100ms"
retry_max_delay: "1s"
retry_jitter: 0.1

timeout: "30s"
```

**Use case**: Testing with flaky APIs or network issues

---

## Pattern 6: TLS Configuration (Enterprise)

```yaml
suite: "secure-api-tests"
base_url: https://api.example.com

tls:
  ca_file: /path/to/ca.crt
  cert_file: /path/to/client.crt
  key_file: /path/to/client.key
  insecure_skip_verify: false

timeout: "30s"
```

**Use case**: Testing APIs with mutual TLS authentication

---

## Pattern 7: Proxy Configuration

```yaml
suite: "internal-api-tests"
base_url: https://api.example.com

proxy: http://proxy.example.com:8080

timeout: "30s"
```

**Use case**: Testing internal APIs through corporate proxy

---

## Pattern 8: Label Validation

```yaml
suite: "label-validation-tests"

labels:
  priority:
    enum: ["critical", "high", "medium", "low"]
  environment:
    enum: ["dev", "staging", "prod"]
  team:
    pattern: "^[a-z]{2,10}-[a-z0-9]{3,10}$"

timeout: "30s"
```

**Use case**: Enforcing label consistency across tests

---

## Pattern 9: Consumer-Managed Environment

```yaml
# gokata.yml - Minimal, consumer handles env
suite: "default"

http:
  base_url: ${BASE_URL:-https://api.example.com}
  timeout: ${TIMEOUT:-30s}

env:
  DB_HOST: ${DB_HOST:-localhost}
  DB_PASSWORD: ${DB_PASSWORD}
```

**Usage**:
```bash
# Consumer A
BASE_URL=https://consumer-a-api.example.com \
DB_HOST=consumer-a-db.example.com \
gokata run suite.yaml

# Consumer B
BASE_URL=https://consumer-b-api.example.com \
DB_HOST=consumer-b-db.example.com \
gokata run suite.yaml
```

**Use case**: Multiple consumers, each manages their own environment

---

## Pattern 10: Public Runner (Enterprise)

```yaml
# gokata.yml - Shared by all customers
suite: "public-tests"

http:
  base_url: https://api.example.com
  timeout: "30s"

env:
  DB_HOST: ${DB_HOST:-localhost}
  DB_PASSWORD: ${DB_PASSWORD}
  API_KEY: ${API_KEY}
  CUSTOMER_ID: ${CUSTOMER_ID}
  TENANT: ${TENANT}
```

**Usage**:
```bash
# Single public runner
gokata serve --port 8080

# Customer A's run
DB_HOST=customer-a-db.example.com \
API_KEY=customer-a-key \
CUSTOMER_ID=customer-a \
gokata run suite.yaml

# Customer B's run
DB_HOST=customer-b-db.example.com \
API_KEY=customer-b-key \
CUSTOMER_ID=customer-b \
gokata run suite.yaml
```

**Use case**: Single runner serving multiple customers with isolated environments

---

## Pattern 11: Complete Enterprise Configuration

```yaml
suite: "full-enterprise-tests"

# HTTP Client
base_url: https://api.example.com
timeout: "30s"
retry: 3
retry_base: "100ms"
retry_max_delay: "1s"
retry_jitter: 0.1
http_log: true
max_body_bytes: 1024000
cookies: true
proxy: http://proxy.example.com:8080

# TLS
tls:
  ca_file: /path/to/ca.crt
  cert_file: /path/to/client.crt
  key_file: /path/to/client.key
  insecure_skip_verify: false

# Service URLs
service_base_urls:
  auth: https://auth.example.com
  api: https://api.example.com
  payment: https://payment.example.com

# Labels
labels:
  priority:
    enum: ["critical", "high", "medium", "low"]
  environment:
    enum: ["dev", "staging", "prod"]
  team:
    pattern: "^[a-z]{2,10}-[a-z0-9]{3,10}$"

# Events
events:
  owner: runner

# Data
data:
  source: auto

# Authoring
authoring:
  source: yaml

# Run Context
run_context: "default"

# Extra
extra:
  environment: production

# Plugins
plugins:
  custom_plugin:
    enabled: true
    option: value
```

**Use case**: Full enterprise test configuration