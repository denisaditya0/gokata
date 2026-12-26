# gokata.yml Complete Reference

**Source**: `config/config.go` | **Type**: YAML Configuration

---

## Field Reference

### HTTP Client Configuration

#### `suite`
- **Type**: `string`
- **Required**: No
- **Default**: `"default"` (inferred from filename)
- **Description**: Test suite name for reporting and grouping
- **Auto-Detection**: Inferred from filename (`gokata.yml` → `"gokata"`, `config.yaml` → `"config"`)

#### `base_url`
- **Type**: `string`
- **Required**: No
- **Default**: -
- **Description**: Base URL for HTTP requests. Overrides `BASE_URL` environment variable.
- **Auto-Detection**: Uses `BASE_URL` environment variable if empty
- **Validation**: Must be absolute HTTP(S) URL without credentials, query, or fragment

#### `timeout`
- **Type**: `string`
- **Required**: No
- **Default**: `"30s"` (hardcoded in defaults())
- **Description**: Request timeout duration
- **Validation**: Must be positive duration (e.g., `"30s"`, `"1m"`, `"500ms"`)

#### `retry`
- **Type**: `integer`
- **Required**: No
- **Default**: `0`
- **Description**: Number of retry attempts for failed requests
- **Validation**: Must be non-negative

#### `retry_base`
- **Type**: `string`
- **Required**: No
- **Default**: -
- **Description**: Base delay between retries
- **Validation**: Must be positive duration

#### `retry_max_delay`
- **Type**: `string`
- **Required**: No
- **Default**: -
- **Description**: Maximum delay between retries
- **Validation**: Must be positive duration

#### `retry_jitter`
- **Type**: `*float64`
- **Required**: No
- **Default**: -
- **Description**: Random jitter (0.0 to 1.0) to add randomness to retry delays
- **Validation**: Must be between 0 and 1

#### `http_log`
- **Type**: `*bool`
- **Required**: No
- **Default**: `true`
- **Description**: Enable/disable HTTP request/response logging to console
- **Usage**: Use `false` to suppress verbose HTTP logging

#### `max_body_bytes`
- **Type**: `int64`
- **Required**: No
- **Default**: `1024000` (1MB)
- **Description**: Maximum response body size to read
- **Validation**: Must be non-negative

#### `cookies`
- **Type**: `bool`
- **Required**: No
- **Default**: `true`
- **Description**: Enable/disable cookie handling in HTTP client

#### `proxy`
- **Type**: `string`
- **Required**: No
- **Default**: -
- **Description**: HTTP/HTTPS/SOCKS5 proxy URL
- **Validation**: Must be absolute proxy URL
- **Supported Schemes**: `http`, `https`, `socks5`, `socks5h`

---

### TLS Configuration

#### `tls.ca_file`
- **Type**: `string`
- **Required**: No
- **Default**: -
- **Description**: Path to CA certificate file for TLS verification
- **Usage**: Relative to config file's directory when present

#### `tls.cert_file`
- **Type**: `string`
- **Required**: No
- **Default**: -
- **Description**: Path to client certificate file
- **Constraint**: Must be set with `tls.key_file`

#### `tls.key_file`
- **Type**: `string`
- **Required**: No
- **Default**: -
- **Description**: Path to client private key file
- **Constraint**: Must be set with `tls.cert_file`

#### `tls.insecure_skip_verify`
- **Type**: `bool`
- **Required**: No
- **Default**: `false`
- **Description**: Skip TLS certificate verification
- **Warning**: Not recommended for production

---

### Service Base URLs

#### `service_base_urls.<name>`
- **Type**: `map[string]string`
- **Required**: No
- **Default**: -
- **Description**: Absolute HTTP(S) URL for named services
- **Validation**: Service name must not have surrounding whitespace

**Example**:
```yaml
service_base_urls:
  auth: https://auth.example.com
  api: https://api.example.com
  payment: https://payment.example.com
```

---

### Labels

#### `labels.<namespace>`
- **Type**: `map[string]LabelRule`
- **Required**: No
- **Default**: -
- **Description**: Label validation rules for test organization

**Nested Fields**:
- `enum`: `Array[string]` - Allowed values
- `pattern`: `string` - Regular expression pattern

**Example**:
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

### Events

#### `events.owner`
- **Type**: `string`
- **Required**: No
- **Default**: `"runner"`
- **Description**: Controls who owns suite boundary events
- **Options**: `"runner"` or `"hooks"`

---

### Data

#### `data.source`
- **Type**: `string`
- **Required**: No
- **Default**: `"auto"`
- **Description**: Fixture loading source
- **Options**: `"auto"` (load from `tests/data`) or `"hooks"`

---

### Authoring

#### `authoring.source`
- **Type**: `string`
- **Required**: No
- **Default**: `"yaml"`
- **Description**: Scenario authoring source
- **Options**: `"yaml"` (scenarios/*.yml) or `"go"` (RunScenarios registrations)

---

### Run Context

#### `run_context`
- **Type**: `string`
- **Required**: No
- **Default**: -
- **Description**: Custom run context for grouping or filtering

---

### Extra Fields

#### `extra.<key>`
- **Type**: `map[string]any`
- **Required**: No
- **Default**: -
- **Description**: Arbitrary custom fields for extensibility

---

### Plugins

#### `plugins.<name>`
- **Type**: `map[string]map[string]any`
- **Required**: No
- **Default**: -
- **Description**: Plugin configuration

---

## Environment Variables

The `env` block provides environment variable interpolation using `${VAR:-default}` syntax:

```yaml
env:
  DB_HOST: ${DB_HOST:-localhost}      # Default to localhost
  DB_PORT: ${DB_PORT:-5432}           # Default to 5432
  DB_USER: ${DB_USER:-postgres}       # Default to postgres
  DB_PASSWORD: ${DB_PASSWORD}         # Required, no default
  API_KEY: ${API_KEY}                 # Required, no default
  DEBUG: ${DEBUG:-false}              # Default to false
  LOG_LEVEL: ${LOG_LEVEL:-info}       # Default to info
```

**Interpolation Rules**:
- `${VAR:-default}`: Use default if VAR is not set
- `${VAR}`: Use value, no default (required)
- Environment variables are expanded at load time

---

## Auto-Detection Summary

| Field | Auto-Detection Method | Default |
|-------|----------------------|---------|
| `suite` | Inferred from filename | `"default"` |
| `base_url` | `BASE_URL` environment variable | - |
| `timeout` | Hardcoded | `"30s"` |
| `data.source` | Hardcoded | `"auto"` |
| `events.owner` | Hardcoded | `"runner"` |
| `authoring.source` | Hardcoded | `"yaml"` |

---

## Validation Rules

### Duration Fields
- `timeout`, `retry_base`, `retry_max_delay`
- Must be positive duration
- Format: `"5s"`, `"30s"`, `"1m"`, `"500ms"`
- Must be greater than 0

### URL Fields
- `base_url`, `service_base_urls`
- Must be absolute HTTP(S) URL
- Cannot contain credentials (`user:pass@host`)
- Cannot contain query parameters or fragments
- Examples: `https://api.example.com`, `http://localhost:3000`

### Proxy URL
- `proxy`
- Must be absolute proxy URL
- Supported schemes: `http`, `https`, `socks5`, `socks5h`
- Examples: `http://proxy.example.com:8080`, `socks5://proxy.example.com:1080`

### TLS Files
- `tls.cert_file` and `tls.key_file`
- Must be set together or not at all
- Relative paths resolved from config file directory

### Labels
- `labels.<namespace>`
- Unknown label namespaces fail validation
- Enum values must match exactly
- Pattern must be valid regular expression

### Retry Jitter
- `retry_jitter`
- Must be between 0.0 and 1.0

---

## Best Practices

### ✅ Do

1. **Use environment variables for secrets**
   ```yaml
   env:
     DB_PASSWORD: ${DB_PASSWORD}
     API_KEY: ${API_KEY}
   ```

2. **Provide sensible defaults**
   ```yaml
   timeout: "30s"
   retry: 3
   ```

3. **Use labels for organization**
   ```yaml
   labels:
     priority: ["critical", "high", "medium", "low"]
   ```

4. **Keep config flat**
   - Avoid deep nesting (max 4-5 levels)
   - Use anchors and merge keys for DRY

### ❌ Don't

1. **Never commit secrets**
   ```yaml
   # ❌ BAD
   DB_PASSWORD: "super-secret"
   ```

2. **Don't hardcode credentials**
   ```yaml
   # ❌ BAD
   api_key: abc123
   ```

3. **Don't over-configure**
   - Start simple, add complexity as needed

4. **Don't use deep nesting**
   ```yaml
   # ❌ BAD
   http:
     client:
       config:
         timeouts:
           request: ...
   ```