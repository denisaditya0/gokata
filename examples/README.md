# Configuration Examples

This directory contains examples demonstrating the new configuration features added to the gokata framework.

## Features Demonstrated

### 1. Database Configuration

The framework now supports multiple named database connections with advanced connection pooling settings.

#### Example Configuration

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
    max_open_conns: 20
    max_idle_conns: 10
  analytics:
    driver: sqlite
    dsn: analytics.db
    max_open_conns: 5
    max_idle_conns: 2
```

#### Key Features

- **Multiple Named Connections**: Define different database connections for different services
- **Connection Pooling**: Configure maximum open and idle connections
- **Connection Lifetime**: Control how long connections can be reused
- **Ping Timeout**: Configure timeout for database health checks
- **Environment Variables**: Support for interpolating environment variables in DSNs

#### Usage

```go
// Load configuration
cfg, err := config.Load("config.yml")

// Access a specific database connection
if billingDB, ok := cfg.Database["billing"]; ok {
    db, err := sql.Open(billingDB.Driver, billingDB.DSN)
    // Configure connection pool
    db.SetMaxOpenConns(billingDB.MaxOpenConns)
    db.SetMaxIdleConns(billingDB.MaxIdleConns)
    // ...
}

// Or use dbx to open a named database with its pool settings
db, err := dbx.OpenConfig(cfg, "orders")
```

#### Statement builder and typed response

`dbx/request` builds SQL statements (no I/O) and `dbx/response` holds the
typed result (no I/O), mirroring `httpx/request` and `httpx/response`:

```go
req := request.New("SELECT id, name FROM users WHERE id = ?").Arg(42)
resp, err := db.Execute(ctx, req)
if err != nil {
    return err
}

type User struct {
    ID   int64  `db:"id"`
    Name string `db:"name"`
}
var user User
if err := resp.Decode(&user); err != nil {
    return err
}
name, err := resp.String("name")

// Write statements: call Exec so the driver uses ExecContext
res, err := db.Execute(ctx, request.New("DELETE FROM users WHERE id = ?").Exec().Arg(42))
affected := res.RowsAffected
```

`Response` also offers `Count`, `Row`, `Value`, `Int`, `Bool`, `DecodeAll`, and
`Named` arguments via `request.Named`.

#### Generic validation without JMESPath

`validate` has a kind-agnostic base over plain Go values, so database rows and
user-registered keyword kinds can assert typed expected results without a query
language:

```go
validate.Len(resp.Rows, 1)
validate.Field(resp.Rows[0], "user_name", "alice")
validate.FieldExists(resp.Rows[0], "active")
validate.Matches(resp.Rows[0], map[string]any{"id": int64(7), "active": true})
validate.JSONSchema(resp.Rows[0], schema)
```

`Equal`, `Exists`, `NotEmpty`, and `GreaterThan` are also available. All of them
route through `checks.Assert`, so scan/dry runs record the check without failing.
Run the standalone demo: `cd examples/validate && go run main.go`.

### 2. Enhanced HTTP Configuration

The HTTP client now supports advanced transport configuration.

#### Example Configuration

```yaml
http_transport:
  max_idle_conns: 100
  idle_conn_timeout: 90s
  tls_handshake_timeout: 10s
  expect_continue_timeout: 1s
  max_idle_conns_per_host: 10
```

#### Key Features

- **Connection Pooling**: Control maximum idle connections and timeouts
- **TLS Configuration**: Configure TLS handshake timeout
- **Per-Host Settings**: Control connections per host separately
- **Timeout Configuration**: Fine-grained timeout control

#### Usage

```go
// Create HTTP client with transport configuration
transport := httpx.NewTransport(
    nil, // TLS config
    nil, // Proxy function
    &cfg.HTTPTransport,
)

client := &http.Client{
    Transport: transport,
    Timeout:   time.Duration(cfg.Timeout),
}
```

### 3. Service Host Configuration

Support for multiple hosts per service with load balancing capabilities.

#### Example Configuration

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

#### Key Features

- **Multiple Endpoints**: Define multiple hosts for the same service
- **Priority-based Selection**: Higher priority hosts are selected first
- **Timeout Configuration**: Individual timeout per host
- **Load Balancing**: Framework can select hosts based on priority

#### Usage

```go
// Find the highest priority host for a service
var selectedHost *config.ServiceHostConfig
for _, host := range cfg.ServiceHosts {
    if host.Name == serviceName {
        if selectedHost == nil || host.Priority > selectedHost.Priority {
            selectedHost = &host
        }
    }
}

// Make request to selected host
req, err := http.NewRequest("GET", selectedHost.BaseURL+"/endpoint", nil)
```

### 4. Service Base URLs

Configure base URLs for different services.

#### Example Configuration

```yaml
service_base_urls:
  payment-gateway: https://payments.example.com
  reporting-api: https://reports.example.com
```

#### Usage

```go
// Get base URL for a specific service
baseURL := cfg.ServiceBaseURLs["payment-gateway"]
req, err := http.NewRequest("GET", baseURL+"/endpoint", nil)
```

### 5. Keyword Kind Registration

Register services with different kinds (database, HTTP, etc.).

#### Example Usage

```go
// Register a database service
registry.RegisterServiceSteps("oracle-billing", steps, registry.Kind(registry.KindDatabase))

// Register an HTTP service
registry.RegisterServiceSteps("payment-gateway", steps, registry.Kind(registry.KindHTTP))
```

## Running the Examples

1. Set up environment variables for database DSNs:
   ```bash
   export BILLING_DSN="postgres://user:pass@localhost/billing"
   export ORDERS_DSN="mysql://user:pass@localhost/orders"
   ```

2. Run the database example:
   ```bash
   cd examples/database
   go run main.go
   ```

3. Run the HTTP example:
   ```bash
   cd examples/http
   go run main.go
   ```

## Best Practices

1. **Use Named Connections**: Use different database connections for different services
2. **Configure Connection Pools**: Set appropriate pool sizes based on your application's needs
3. **Set Timeouts**: Always configure timeouts for both HTTP requests and database operations
4. **Use Priorities**: Set priorities for service hosts to ensure failover works correctly
5. **Environment Variables**: Use environment variables for sensitive data like database passwords

## Migration Guide

If you're upgrading from an older version of gokata:

1. **Database Configuration**: If you were using a single database, you can now define it as a named connection
2. **HTTP Transport**: Your existing HTTP configuration will continue to work, but you can now use the new transport options
3. **Service Configuration**: Your existing service configurations will continue to work, but you can now use multiple hosts per service

For more information, see the main gokata documentation.