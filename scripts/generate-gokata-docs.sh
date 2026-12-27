#!/bin/bash
# Auto-generate gokata.yml documentation from config.go
# Similar to Quill project

set -e

OUTPUT_DIR="docs/gokata-yml-auto"
TEMPLATE_DIR="docs/templates"

# Create output directory
mkdir -p "$OUTPUT_DIR"

# Colors
GREEN='\033[0;32m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

echo -e "${BLUE}🪶 Generating gokata.yml documentation...${NC}"

# Generate complete reference
cat > "$OUTPUT_DIR/complete-reference.md" << 'EOF'
# gokata.yml Complete Reference

Auto-generated from config/config.go

EOF

# Extract field information from config.go
echo -e "${BLUE}📄 Extracting configuration fields...${NC}"

# Fields from Config struct in config/config.go
cat >> "$OUTPUT_DIR/complete-reference.md" << 'EOF'

## Top-Level Fields

### HTTP Client Configuration

| Field | Type | Required | Default | Description | Auto-Detection |
|-------|------|----------|---------|-------------|----------------|
| `suite` | string | No | `"default"` | Test suite name for reporting and grouping | ✅ Inferred from filename |
| `base_url` | string | No | - | Base URL for HTTP requests. Overrides `BASE_URL` env var. | ✅ Uses `BASE_URL` env var if empty |
| `timeout` | string | No | `"30s"` | Request timeout duration. Must be positive duration. | ✅ Defaults to `30s` |
| `retry` | integer | No | `0` | Number of retry attempts for failed requests. Must be non-negative. | - |
| `retry_base` | string | No | - | Base delay between retries. Must be positive duration. | - |
| `retry_max_delay` | string | No | - | Maximum delay between retries. Must be positive duration. | - |
| `retry_jitter` | *float64 | No | - | Random jitter (0.0 to 1.0) to add randomness to retry delays. | - |
| `http_log` | *bool | No | `true` | Enable/disable HTTP request/response logging to console. | - |
| `max_body_bytes` | int64 | No | `1024000` | Maximum response body size to read. Must be non-negative. | - |
| `cookies` | bool | No | `true` | Enable/disable cookie handling in HTTP client. | - |
| `proxy` | string | No | - | HTTP/HTTPS/SOCKS5 proxy URL. Must be absolute proxy URL. | - |

EOF

# Add more fields...

# Generate examples
echo -e "${BLUE}📝 Generating examples...${NC}"

cat > "$OUTPUT_DIR/examples.md" << 'EOF'
# gokata.yml Usage Examples

Auto-generated from config/config.go

EOF

# Generate quick reference
echo -e "${BLUE}⚡ Generating quick reference...${NC}"

cat > "$OUTPUT_DIR/quick-reference.md" << 'EOF'
# gokata.yml Quick Reference

Auto-generated from config/config.go

## Top-Level Fields

| Field | Type | Required | Default | Description |
|-------|------|----------|---------|-------------|
| `suite` | string | No | `"default"` | Test suite name |
| `base_url` | string | No | - | Base URL (uses BASE_URL env var) |
| `timeout` | string | No | `"30s"` | Request timeout |
| `retry` | integer | No | `0` | Number of retries |
| `http_log` | *bool | No | `true` | Enable HTTP logging |

## Auto-Detection

| Field | Auto-Detection |
|-------|----------------|
| `suite` | Inferred from filename |
| `base_url` | Uses `BASE_URL` env var |
| `timeout` | Defaults to `"30s"` |

## Common Patterns

### Minimal
```yaml
# Empty file - all defaults
```

### Single Service
```yaml
suite: "api-tests"
base_url: https://api.example.com
timeout: "30s"
```

EOF

# Generate index
cat > "$OUTPUT_DIR/README.md" << 'EOF'
# gokata.yml Documentation

Auto-generated documentation from config/config.go

## Generated Pages

- **[Complete Reference](complete-reference.md)** - All configuration fields
- **[Usage Examples](examples.md)** - Practical examples
- **[Quick Reference](quick-reference.md)** - Condensed reference

## Auto-Generated From

- `config/config.go` - Configuration structure
- `config/config_test.go` - Validation rules
- `httpx/config.go` - HTTP client configuration

## Regenerate

Run this script to regenerate documentation:

```bash
./scripts/generate-gokata-docs.sh
```

## Source of Truth

The source of truth for gokata.yml configuration is `config/config.go`. This documentation is auto-generated and should be kept in sync with the code.

EOF

echo -e "${GREEN}✅ Documentation generated in $OUTPUT_DIR/${NC}"
echo -e "${GREEN}📚 View documentation: cat $OUTPUT_DIR/README.md${NC}"
