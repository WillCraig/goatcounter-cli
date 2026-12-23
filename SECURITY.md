# Security

This note records where `gcli` uses cryptography and what its posture is.
It describes this repository today, not a promise about servers `gcli` talks to.

## Crypto inventory

| Area | Where | What is used |
| --- | --- | --- |
| HTTP/TLS (client) | `api.blood` over Blood's `pkg/http` (`http.ClientFetch` with TLS) | Blood `pkg/http` plus `pkg/tls` connection handling. `gcli` ships, loads, and pins no certificates; the Blood TLS layer uses system roots. Blood's TLS implementation is early pre-alpha and **unaudited** — do not treat it as production-grade cryptography. |
| Signing | — | Nothing is signed. No cosign, GPG, or Authenticode signature in CI or release assets. |
| Hashing | `install.sh`; release workflow | SHA-256 only. The release workflow writes `checksums.txt`; `install.sh` recomputes the archive's SHA-256 (`sha256sum` or `shasum -a 256`) and refuses to install on mismatch. |
| Stored secrets | `config.blood`; `GOATCOUNTER_TOKEN` env var | The GoatCounter API token, as plaintext, in the environment or in `~/.config/goatcounter/config` (`%APPDATA%\goatcounter\config` on Windows). On Unix the file must be mode `0600` or stricter — a group/other-readable file is rejected (exit 3). The token is sent as a `Bearer` header to the configured API host, is never taken from command-line arguments, and is replaced with `[redacted]` in error output when at least 8 characters long. It is not encrypted at rest; protecting the file and environment is the user's job. |
| Release downloads | `install.sh` | Fetched from GitHub over HTTPS (`curl -fsSL`) and verified against the SHA-256 in `checksums.txt` from the same release. |

## Transport and redirect rules

`gcli` sends the bearer token only to `--url`, `url=` in the config file, or the chosen `https://<code>.goatcounter.com` origin. Redirects are followed only to the same host and port, up to four hops; a cross-host redirect is refused before the token can be forwarded. URLs with credentials are rejected. `--url` is validated as an origin (`http` or `https` only), and a trailing `/api/v0` or `/api` is removed.

## Reporting

Report suspected vulnerabilities privately to the repository owner rather than opening a public issue with exploitation details.
