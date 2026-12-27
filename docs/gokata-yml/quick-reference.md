# gokata.yml Quick Reference

**Source**: generated from `config/config.go` by `gokata doc`

| Field | Type | Default | Description |
| --- | --- | --- | --- |
| `suite` | string |  | Test suite name for reporting and grouping |
| `base_url` | string |  | Fallback absolute URL for requests. `BASE_URL` overrides this |
| `timeout` | string | "30s" | Per-request deadline |
| `retry` | integer |  | Number of automatic retry attempts for failed idempotent requests (429, 5xx or transport errors) |
| `retry_base` | string | "250ms" | Base backoff between retries |
| `retry_max_delay` | string | "5s" | Cap on the retry backoff |
| `retry_jitter` | number | 0.2 | Random jitter mixed into the retry delay (0.0 to 1.0) |
| `http_log` | boolean | true | Log requests and responses to the console |
| `max_body_bytes` | integer | 10485760 (10 MiB) | Maximum response body size read into memory |
| `cookies` | boolean | false | Enable an in-memory cookie jar for the run |
| `proxy` | string |  | Proxy URL. Unset keeps the environment proxy (and NO_PROXY) |
| `tls.ca_file` | string |  | PEM CA bundle to trust for TLS connections |
| `tls.cert_file` | string |  | Client certificate (PEM). Must be set with key_file |
| `tls.key_file` | string |  | Client private key (PEM). Must be set with cert_file |
| `tls.insecure_skip_verify` | boolean |  | Skip server certificate verification |
| `service_base_urls.<name>` | string |  | Base URL for one named service |
| `service_hosts.<name>.name` | string |  | Service name this host belongs to |
| `service_hosts.<name>.base_url` | string |  | Absolute URL for this host |
| `service_hosts.<name>.timeout` | string |  | Per-host request deadline |
| `service_hosts.<name>.priority` | integer |  | Lower values win within a failover group |
| `database.<name>.driver` | string |  | SQL driver (e.g. postgres) |
| `database.<name>.dsn` | string |  | Data source name. `${VAR}` interpolation is resolved by the client |
| `database.<name>.max_open_conns` | integer |  | Maximum open connections |
| `database.<name>.max_idle_conns` | integer |  | Maximum idle connections |
| `database.<name>.conn_max_lifetime` | string |  | Maximum connection lifetime |
| `database.<name>.conn_max_idle_time` | string |  | Maximum idle connection time |
| `database.<name>.ping_timeout` | string |  | Deadline for Ping (connection health check) |
| `http_transport.max_idle_conns` | integer |  | Maximum idle connections kept by the transport |
| `http_transport.idle_conn_timeout` | string |  | Idle connection lifetime |
| `http_transport.tls_handshake_timeout` | string |  | TLS handshake deadline |
| `http_transport.expect_continue_timeout` | string |  | Timeout waiting for expect-continue |
| `http_transport.max_idle_conns_per_host` | integer |  | Maximum idle connections kept per host |
| `run_context` | string |  | Run context name used for reporting and grouping |
| `labels.<name>.enum` | list |  | Allowed values for the namespace |
| `labels.<name>.pattern` | string |  | Regular expression the value must match |
| `events.owner` | string |  | Who writes suite boundary events and merges parallel streams |
| `data.source` | string |  | Where fixtures come from |
| `authoring.source` | string |  | Where scenarios are authored |
| `extra.<name>` | any |  | Free-form extension point for client-specific data. Ignored by the framework |
| `plugins.<name>` | map |  | Free-form plugin configuration. Each plugin receives its section |

Details: see [Complete reference](complete-reference.md).

