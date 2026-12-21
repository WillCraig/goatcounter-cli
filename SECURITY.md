# Security

This note records where `gcli` uses cryptography and what its
post-quantum posture is, so the inventory does not have to be
rediscovered from scratch. It is a description of this repository
today, not a promise about servers `gcli` talks to.

## Crypto inventory

| Area | Where | What is used |
| --- | --- | --- |
| TLS (client) | `internal/cli/cli.go` `defaultHTTP()`; `internal/api/client.go` `Client.http()` fallback | Stdlib `net/http` with `Transport` left `nil`. No `crypto/tls` import, no custom `tls.Config`, no `CurvePreferences`, no `InsecureSkipVerify` anywhere in production Go code. Only a request timeout and a same-host redirect check are set. Certificate verification is the stdlib default. |
| Certificates | — | `gcli` ships, loads, and pins no certificates. It trusts the operating system / Go root store via the stdlib, exactly like any other Go program. |
| Key exchange | (via TLS) | Nothing is implemented by hand. Key exchange comes from `crypto/tls` in the stdlib, negotiated per connection. |
| Signing | — | Nothing is signed: no cosign, GPG, Authenticode, or notarization in `.goreleaser.yaml` or the workflows. There is no ML-DSA (or ECDSA/Ed25519) signature surface. |
| Hashing | `install.sh`; `.goreleaser.yaml` `checksum:` block | SHA-256 only. Goreleaser writes `checksums.txt`; `install.sh` recomputes the archive's SHA-256 (`sha256sum` or `shasum -a 256`) and refuses to install on mismatch. No MD5/SHA-1. Go code imports no `crypto/*` hash packages. |
| Stored secrets | `internal/config/config.go`; `GOATCOUNTER_TOKEN` env var | The GoatCounter API token, as plaintext, in the environment or in `~/.config/goatcounter/config` (`%APPDATA%\goatcounter\config` on Windows). On Unix the file must be mode `0600` or stricter — a group/other-readable file is rejected. The token is sent as a `Bearer` header over the API connection, is never taken from command-line arguments, and is redacted from error output. It is not encrypted at rest; protecting the file (0600) and the environment is the user's job. |
| Release downloads | `install.sh` | Fetched from `https://github.com/...` over HTTPS (`curl -fsSL`) and verified against the SHA-256 in `checksums.txt` from the same release (see Hashing). |
| CI / release jobs | `.github/workflows/ci.yml`, `release.yml` | Go toolchain is resolved from `go.mod` (`go-version-file`). No signing steps. |

## Post-quantum posture

`gcli` relies entirely on the Go standard library's TLS defaults, and
the floor that makes those defaults post-quantum-capable is enforced
in `go.mod`:

- `go.mod` says `go 1.24` or higher. Go 1.24 was the first release
  whose default `crypto/tls` curve preferences include the hybrid
  post-quantum group `X25519MLKEM768` (ML-KEM key exchange combined
  with X25519), so a binary built with this toolchain offers it by
  default. Building with Go 1.22 or older would not.
- CI and release builds resolve the toolchain from `go.mod`
  (`go-version-file: go.mod`), so the floor in `go.mod` is the floor
  of the shipped binary — there is no floating `stable` toolchain to
  drift, and no separate pin to forget.
- Production code sets no `Transport`, `tls.Config`, or
  `CurvePreferences` (`defaultHTTP().Transport == nil`), so nothing
  narrows the stdlib defaults down.
- `internal/cli/pq_tls_test.go` (`TestPostQuantumTLSDefaults`) is a
  regression test for both halves of this: it asserts the production
  client leaves the transport alone, and it completes a TLS 1.3
  handshake with stdlib-default curve preferences against a local
  test server restricted to *only* `X25519MLKEM768` (with a
  classical-only client asserted to fail against the same server,
  so success can only mean ML-KEM was negotiated; Go 1.24 does not
  export the negotiated group on `tls.ConnectionState`). It fails
  on a pre-1.24 toolchain and if a custom transport ever drops the
  ML-KEM group.

Caveats:

- This is one side of the handshake. A hybrid group is only actually
  negotiated when the *server* also supports it; against a server
  that does not, the connection falls back to a classical group
  (for example X25519). `gcli` cannot force a server to offer
  ML-KEM.
- TLS 1.3 with ML-KEM protects key exchange in transit, including
  against "harvest now, decrypt later" recording today. It does not
  change the server's own certificates or anything stored server-side.
- ML-DSA is not applicable: `gcli` produces no signatures and
  verifies none beyond the TLS handshake itself.

## Rules for future maintainers

Two changes would silently lose the posture above. Do not make them:

1. **Never lower the `go` directive in `go.mod` below `1.24`.** That
   line is the post-quantum floor for every build CI and releases
   produce. (Raising it further is fine.)
2. **Never set `CurvePreferences`, a custom `tls.Config`, or a custom
   `Transport` on the production HTTP client** (`defaultHTTP()` in
   `internal/cli/cli.go`, or the fallback client in
   `internal/api/client.go`) unless the ML-KEM groups
   (`X25519MLKEM768`) stay in the offered set. The default is `nil`
   transport; keep it that way. `TestPostQuantumTLSDefaults` will
   fail if the transport gains TLS settings that drop ML-KEM.

## Reporting

Report suspected vulnerabilities privately to the repository owner
rather than opening a public issue with exploitation details.
