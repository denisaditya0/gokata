# Security

## Reporting

Report vulnerabilities privately through GitHub's "Report a vulnerability"
advisory on this repository, or by contacting the maintainer directly.
Please do not open a public issue for a vulnerability.

## Redaction

`events.Redact` masks values under credential-shaped keys (`password`, `passwd`,
`token`, `authorization`, `secret`, `cookie`, `api_key`, `api-key`,
`credential`, `private_key`, `private-key`, `access-key`) in emitted events,
the `httpx` console log, history and report
JSON. `events.RedactText` also masks free text: values of environment variables
with credential-shaped names (at least 8 characters), PEM private-key blocks,
URL userinfo and query credentials, `Authorization:` values, bearer tokens and
JWTs. `report.Render` applies `report.RedactResult`, so every format — including
client renderers — sees masked spec messages.

Not masked: generic base64 strings or hashes, URL path segments, `${VAR}`
placeholders (they name variables, so masking them would break E007), values
supplied from mounted files (no value registry), and the raw `ginkgo.json`
artifact. Reports are derived views; keep artifacts access-controlled.

The SSE replay endpoint re-masks each line, so artifacts written before this
redaction was introduced are safe on replay. Ginkgo's own failure output reaches
the CI console before it becomes an event; restrict access to CI logs.

## Credentials and auth

Credentials belong in the environment or a secret store, never in
`gokata.yml`, scenario files, or `data/` fixtures. Use `${VAR}` placeholders.
`secrets.Interpolate` resolves them at execution time; missing values report
only the variable name.

`gokata serve` binds to `127.0.0.1:8080` by default. Authentication is optional
and off by default (D5); enable it with `GOKATA_AUTH_USER` plus
`GOKATA_AUTH_PASSWORD` or `GOKATA_AUTH_PASSWORD_FILE` and terminate TLS at a
reverse proxy — HTTP Basic credentials are encoded, not encrypted. Prefer the
password file where process listings are visible. The suite subprocess does not
inherit `GOKATA_AUTH_*` variables. The container image binds `0.0.0.0:8080` so
it works with Docker port publishing: publish only to a private network or put
authentication and TLS in front. The CLI warns when a non-loopback bind is used
without authentication.

## Pre-tag dependency check

Run before each release tag (needs network for the vulnerability database):

```
go list -m all
go mod verify
govulncheck ./...
```

`gokata.yml` configuration is strict: unknown top-level keys fail to load.
