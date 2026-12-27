# gokata.yml

Documentation for the `gokata.yml` client configuration.

This page is generated from `config/config.go` by `gokata doc`.
Edit the config model, then regenerate with `gokata doc`. Do not edit by hand.

## Pages

| Page | Contents |
| --- | --- |
| [Quick reference](quick-reference.md) | One-page field table |
| [Complete reference](complete-reference.md) | Per-field detail |
| [Usage examples](usage-examples.md) | Common configuration patterns |

## Minimal configuration

```yaml
# Empty file - all defaults
```

An empty file uses `timeout: "30s"` and the client defaults
(http_log true, max_body_bytes 10 MiB, retry backoff 250ms-5s with jitter 0.2,
no cookie jar, no proxy, no TLS material).

## Validate

```bash
gokata lint   # loads and validates gokata.yml together with the suite
```

## Related files

- [`config/config.go`](../../config/config.go) - the config model and validation
- [`examples/config-example.yml`](../../examples/config-example.yml) - annotated example
- [`examples/README.md`](../../examples/README.md) - examples of the config in code

