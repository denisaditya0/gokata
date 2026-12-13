# Security

## Reporting

Report vulnerabilities privately through GitHub's "Report a vulnerability"
advisory on this repository, or by contacting the maintainer directly.
Please do not open a public issue for a vulnerability.

## Scope notes

- Run artifacts and console output pass through the redaction list in
  `httpx` (password, token, authorization, secret, cookie, api_key,
  credential) before being written or emitted. If you find a leak outside
  that list, report it.
- Credentials belong in the environment or a secret store, never in
  `gokata.yml`, scenario files, or `data/` fixtures. Use `${VAR}` placeholders.
- The runner (phase 3) injects secrets into a subprocess environment; treat
  its logs as sensitive.
