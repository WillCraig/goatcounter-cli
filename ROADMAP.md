# Roadmap

`gcli` is a dependency-free client for the GoatCounter API. It lists and creates sites, prints the tracking snippet, identifies the token, reads visitor totals with per-day series and breakdowns, and downloads a resumable CSV export. Release builds set `CGO_ENABLED=0`. The module (`github.com/WillCraig/goatcounter-cli`, Go 1.24) imports only the standard library.

This plan keeps that shape. Shipped means the behavior in this repository today. Blockers are the gaps between what the README promises and what exists. Next is the ranked build order. Later is real follow-on work. Boundaries are the decisions that keep the tool small.

Two contracts new work has to keep:

- The token stays in `GOATCOUNTER_TOKEN` or `token=` in the config file. `--token` is a usage error.
- `--json` is additive. `skill/SKILL.md` tells an agent to pass `--json` and to quote only returned fields. New keys are fine. Renaming `total`, `total_events`, `total_utc`, `by_day`, `pages`, `max`, `path_id`, `referrers`, `ref_scheme`, `more_pages`, `more_referrers`, `breakdowns`, `site.code`, `site.dashboard`, or `script` is a break.

GoatCounter's API is the unversioned `/api/v0` described at [goatcounter.com/help/api](https://www.goatcounter.com/help/api) and [goatcounter.com/api.html](https://www.goatcounter.com/api.html). The rate limit there is 4 requests per second, reported in `X-Rate-Limit-Limit`, `X-Rate-Limit-Remaining`, and `X-Rate-Limit-Reset` (seconds until reset).

## Shipped

### Commands

Global flags are `--json`, `--url`, `--help`, and `--version`. Flags may appear before or after the command. A usage error, `--help`, and `--version` return before the config file is read. `--version` prints the GoReleaser `-X` value when `Version` is not `dev`. When `Version` is still `dev`, it prints `Main.Version` from `runtime/debug.ReadBuildInfo`, which is the module version after `go install` of a tag and `(devel)` after a local `go build`. `snippet` with `--url` does not call `config.Load`. Without `--url`, `snippet` uses `url=` from a mode-`0600` file, and a missing file, an unset `HOME` or `APPDATA`, or a group-readable file falls through to `https://<code>.goatcounter.com`. Every other command calls `config.Load` once parsing succeeds.

| Command | Behavior |
| --- | --- |
| `sites` | `GET /api/v0/sites`. Text rows are `id`, `code`, `dashboard`, `link_domain`. An empty list prints `no sites`. JSON is `{"sites":[...]}` with `cname` and `dashboard` as well. |
| `whoami` | `GET /api/v0/me`. Text prints the token name, the site ids on the token, and one permission name per line. JSON is `{"name","sites","permissions"}`. The permission bitfield is decoded as `count` (2), `export` (4), `site-read` (8), `site-create` (16), `site-update` (32), `stats` (64) in `FormatPermissions` order, then any unknown set bit as its integer. The user object, including `email`, is left out. |
| `site create <code> [--link-domain URL]` | `PUT /api/v0/sites` with `code` and, when the flag is set, `link_domain`. The code is a lowercase hostname label, 2–50 characters. `--link-domain` has to be an `http` or `https` URL. |
| `site get <id> [--json] [--url URL]` | `GET /api/v0/sites/{id}`. Text prints `id`, `code`, `dashboard`, `link_domain`, `parent`, `cname`, and `received_data`. JSON is `{"site": {...}}` with those fields; `parent` and `cname` are null when unset. A non-positive or non-integer id is a usage error (exit 2) before any request. Requires `--url` or `url=` in the config file; no goatcounter.com fallback. |
| `site update <id> --link-domain URL [--json] [--url URL]` | `PATCH /api/v0/sites/{id}` with a JSON body containing only `link_domain`; never `POST` or `PUT`, which would replace the site and blank omitted fields. `--link-domain` is required and validated with the same `http`/`https` URL check as `site create`. Missing or invalid values are a usage error (exit 2) before any request. Output and origin rules match `site get`. |
| `snippet <code>` | Prints the `count.js` script tag. No token and no HTTP request. On `goatcounter.com` or `*.goatcounter.com` the script source is `//gc.zgo.at/count.js`. On any other origin it is `{origin}/count.js`. The count URL is `{origin}/count`. |
| `paths <code> [--after ID] [--json] [--url URL]` | `GET /api/v0/paths` with `limit=200`; `--after N` starts at a positive path id, otherwise the first call omits `after`. Follows `more` with `after=<last id>` up to 100 requests; a page with no rows stops. Text prints `id`, `path`, title when non-empty, and `(event)` for events, or `no paths` when empty. JSON is `{"paths":[{"id","path","title","event"}],"more":bool}`, with `paths` `[]` when empty and `more` true only when the cap left rows unread. |
| `stats <code> [--from] [--to] [--top N] [--all] [--path P] [--with LIST] [--previous]` | Three calls, in order, and nothing is written to stdout until all succeed: `GET /api/v0/stats/total`, `GET /api/v0/stats/hits`, `GET /api/v0/stats/toprefs` (or `GET /api/v0/stats/hits/{path_id}` when `--path` is set). With both dates set, `--previous` adds one `GET /api/v0/stats/total` call for the equal-length prior UTC window, prints its date range and totals, and adds a `previous` object to JSON. |
| `export <code> [--out FILE] [--id N] [--start-from-hit-id N]` | `POST /api/v0/export` with `{"format":"csv"}` (plus `start_from_hit_id` when asked), poll `GET /api/v0/export/{id}` until `finished_at` is set, then `GET /api/v0/export/{id}/download`. `--id` resumes without a POST. Gzip bodies are decompressed. |

`stats` sends `start` and `end` as RFC3339. `--from` is `00:00:00Z` on that day. `--to` is `23:59:59Z` on that day. Omitted dates omit the query parameter, and GoatCounter then uses its own default of about the last 7 days. If both dates are set, `--from` after `--to` is a usage error (exit 2) before any request; equal dates are one valid UTC day. `--previous` requires both `--from` and `--to` (usage error exit 2 before any request otherwise). It adds exactly one `GET /api/v0/stats/total` call, for the equal-length UTC window ending the day before `--from`, with the same `--path` query; no hits, referrers, or breakdown calls run for that window and no days are synthesized. JSON adds `previous` (`from`, `to`, `total`, `total_events`, `total_utc`) only when the flag is set, and text prints the previous date range and totals below the current totals. `--top` is sent as `limit`, defaults to 10, and must be 1–100.

Text stats print the site code, the origin, the date range when one was set, `visitors:` (`total`), `events:` (`total_events`), `utc visitors:` (`total_utc`, GoatCounter's denominator for the browser and system tables), one `day  daily` line per day from the API series, pages (`count`, path, title, and `(event)` when `event` is true), referrer names with `ref_scheme` when the API sends it, and a section per `--with` page. Breakdown rows print `count`, then `name` or `id` when `name` is empty, then an integer percentage of `total_utc` when that is non-zero. `more` prints `more pages exist; raise --top`, the same line for referrers, or `more <page> exist; raise --top`, and all of those are suppressed by `--all`. JSON also includes `by_day` on the document and on each page, `max` on each page, `path_id`, `more_pages`, `more_referrers`, and `breakdowns` keyed by page name with `{"rows":[{id,name,count}],"more":bool}`. `id` is omitted when the payload has none. `hourly`, `weekly`, and `monthly` stay in JSON only.

`--path` sends `path_by_name=true` and `include_paths` to `total`, `hits`, and every `--with` page, and passes the string through unchanged so it has to match the `path` field already printed. Referrers then come from `GET /api/v0/stats/hits/{path_id}` with the same `start`, `end`, and `limit`, whose `refs` array is mapped onto the existing `referrers` field. Site-wide `toprefs` is not called in that mode, no `refs` key is added, and a path with zero visitors exits 0 without inventing a `path_id`.

`--all` pages hits with `limit=100` plus `exclude_paths` set to every `path_id` already collected, and pages referrers and breakdowns with `offset` equal to the rows collected so far. `sizes` is skipped because the API ignores `limit` and `offset` there and returns five device buckets (`phone`, `tablet`, `desktop`, `desktophd`, `unknown`). `--all` with `--top` is a usage error. A loop stops after 100 pages on one endpoint and leaves that endpoint's `more` true, so a flag that never clears cannot spin forever.

Every API call retries HTTP 429 twice, sleeping for `X-Rate-Limit-Reset` seconds, or one second when the header is missing. A reset above 30 seconds fails with exit 1 and includes the value. Calls stay serial; nothing is issued in parallel.

`paths` calls `GET /api/v0/paths` with `limit=200` and, when set, `after`. While `more` is true it sends `after` set to the last returned path `id`, capped at the existing 100-page limit; a page reporting `more: true` with no rows stops, and `more` stays true in JSON only when the request cap left rows unread. A non-positive or non-integer `--after`, or `--after` on any other command, is a usage error (exit 2) before any request. 429 handling, redirect policy, and token redaction come from `api.Client`; a missing token exits 3 before any request, and 401/403 exit 3. Text prints one row per path with `id`, `path`, title when non-empty, and `(event)` for events, or `no paths` when empty. JSON is `{"paths":[...],"more":bool}` with `paths` as `[]` when empty and no new keys on any existing command.

`export` polls every second and gives up after 5 minutes (`PollInterval`, `PollTimeout`). The error includes the export id and the resume command `gcli export <code> --id N`. `--id` together with `--start-from-hit-id` is a usage error. JSON includes `last_hit_id` when the API sends it. Status lines go to stderr: `export %d started`, `waiting for export %d` when a response is unfinished, then a byte count. `--json` suppresses those status lines. Without `--out`, plain text streams the CSV to stdout and `--json` puts it in a `csv` string under the 32 MiB cap. With `--out`, the bytes go to a temporary file in the same directory, mode `0600`, renamed into place only after the download finishes, and removed on failure. A streamed download does not use the 32 MiB cap and gets its own 5 minute timeout. A download whose file is gone exits 1, names the id, and does not start a replacement export.

`do` rejects a response body over 32 MiB. A gzip export is checked again after decompression, at the same cap. The CLI HTTP client timeout is 2 minutes for the stats, sites, and export status calls. Redirects stop after 5 hops, and a redirect whose host differs from the original request is refused, including a subdomain, so the bearer token is not sent on that hop.

### Credentials, hosts, and safety

The config file is `~/.config/goatcounter/config`, or `%APPDATA%\goatcounter\config` on Windows. `XDG_CONFIG_HOME` is not read. Keys are `token` and `url` only; any other key is an error. A missing file is success. `GOATCOUNTER_TOKEN` overrides `token=`. There is no `GOATCOUNTER_URL`; the origin is `--url`, then `url=` in the file, then `https://<code>.goatcounter.com` for commands that have a code.

`sites`, `whoami`, `site create`, `site get`, and `site update` have no code of their own. They fail with a usage error until `--url` or `url=` names an existing site or a self-hosted origin. GoatCounter serves the API from a site, not from `https://goatcounter.com`.

On Unix, a config file whose mode is readable by group or other is refused (exit 3) and the error tells the user to `chmod 0600`. That check runs for every command that loads config. `snippet` skips that file and uses the hosted default. Windows does not check the ACL. A missing `HOME` (or `APPDATA` on Windows) fails while resolving the path and exits 1. `snippet` uses the hosted default instead.

Exit codes are 0 success, 1 API or network failure, 2 bad command line, 3 missing token, loose Unix config mode, or HTTP 401 or 403. `--json` errors are one object on stderr, `error` and `exit_code`. The token is replaced with `[redacted]` in error text when it is at least 8 characters. The user agent is `gcli/<version>`. URLs with a username or password are rejected. A trailing `/api/v0` or `/api` on `--url` is stripped; any other path is a usage error.

`snippet` and the hosted dashboard link treat `goatcounter.com` and `*.goatcounter.com` as the hosted service. A `cname` on a site, when set, becomes the dashboard URL (with `https://` added when the value has no scheme). Otherwise a hosted API base becomes `https://<code>.goatcounter.com`, and a self-hosted base stays the API origin.

Tests use `net/http/httptest`. They do not call goatcounter.com. CI runs `go vet` and `go test` on `ubuntu-latest` and `windows-latest` with `go-version: stable`.

### Agent skill

`skill/SKILL.md` is the agent workflow for this CLI: install from the README's sources, run `whoami` to confirm which token is in use, create a site against an existing origin, insert `script` once, mention GoatCounter on an existing privacy page, and summarize a week from `total`, `total_events`, `pages`, and `referrers`, quoting `by_day` and `breakdowns` when present. It tells the agent to say when `more_pages` or `more_referrers` is true, to resume a timed-out export by id, and to avoid committing an export because the CSV can contain session ids and referrer URLs. The skill is a file in this repo. The Homebrew formula's `bin.install "gcli"` and `install.sh` install the binary only.

## Blockers

These are not features. They are the gaps between what the README promises and what exists.

**No release has ever been published.** There is no `v*` tag on `origin`, so no GitHub archive and no `checksums.txt` exist and `install.sh` has nothing to download. `go install github.com/WillCraig/goatcounter-cli/cmd/gcli@latest` builds from module source and does not apply the GoReleaser `-X` flag, so `--version` prints the module version from build info.

**The tap repository does not exist.** `.goreleaser.yaml` publishes the Homebrew formula and the Scoop manifest to `WillCraig/homebrew-tap`, which returns 404. The release workflow supplies only `GITHUB_TOKEN`, which `README.md` already says can publish this repository only. Because GoReleaser runs the brew and scoop publishers after it uploads archives, the first `v*` tag — the tag that is supposed to make `install.sh` work — fails at that step.

**CI does not cover a platform the release ships.** GoReleaser builds `darwin`, `linux`, and `windows`, but `.github/workflows/ci.yml` runs only `ubuntu-latest` and `windows-latest`. It also pins `go-version: stable` while `go.mod` says `go 1.22`, so a later toolchain can change the build between the test job and the release job.

**Package defaults are unsafe.** `api.Client` with a nil `HTTP` field falls back to `http.DefaultClient`, which follows a redirect to a subdomain and forwards `Authorization` there. The CLI always sets `HTTP`, so today this is a latent trap for any caller of the package rather than a live bug in the binary.

## Next

Ranked. Small, concrete, and each one leaves the current JSON keys in place.

1. **Make text output terminal-safe.** `pages[].title`, `pages[].path`, and `referrers[].name` are attacker-influenced site data, and `writeStatsText` writes them raw, so a title carrying `ESC ]0;…` retargets the window title or clears the screen. Strip C0 and C1 control bytes except tab in text mode; JSON is already escaped. *Why:* a terminal escape is a cheap, invisible way to mislead whoever runs `gcli stats`.
2. **Escape the snippet attributes.** `snippetFor` concatenates the origin into `data-goatcounter="…"` and `src="…"` with no escaping, and `NormalizeBase` accepts a host containing a quote, which yields a `script` value that breaks out of the attribute. Escape the attribute values and reject quotes and angle brackets in the host. *Why:* the skill tells an agent to paste `script` verbatim into a layout, so a bad `url=` becomes injected markup.
3. **One redirect policy for the package.** Give `api.Client` the same `CheckRedirect` the CLI builds, so a nil `HTTP` field cannot forward the token to a subdomain. *Why:* the safety property is currently a property of one caller, not of the client.
4. **Pin the toolchain and test on macOS.** Set `go-version-file: go.mod` in both workflows and add `macos-latest` to the test matrix. *Why:* it closes the gap where the tested compiler and the released compiler drift, and the release ships a platform CI never exercises.
5. **Decode recorded API fixtures in tests.** Add `testdata` payloads for `HitList`, `Total`, `StatPage`, `Export`, and `me`, and assert the decoded structs. *Why:* a renamed or dropped API field currently passes silently, since every test hand-writes its own JSON.
6. **Chunk `--all` hit paging.** Hits paging accumulates every collected `path_id` into one `exclude_paths` query, which grows about 492 bytes per 100-row page and reaches about 48 KB by the 99th page. Chunk the exclusion list or fail with a clear error when the request line is too long. *Why:* a self-hosted site behind a proxy with an 8 KB request line fails at roughly page 17 with an opaque 414.
7. **Read `XDG_CONFIG_HOME`, and add `gcli config path`.** Prefer `$XDG_CONFIG_HOME/goatcounter/config` and still accept `~/.config/goatcounter/config` when the XDG file is absent. `config path` prints the resolved path without opening the file. *Why:* the path rule is the first thing a new user has to discover, and printing it is the cheapest possible diagnostic.
8. **Shipped — compare with the previous window.** With both `--from` and `--to` set, `stats --previous` makes one extra total call for the equal-length window immediately before `--from`, prints those totals beside the current ones, and adds a `previous` JSON object; without the flag no second call happens. It does not synthesize days the API did not return. *Why:* "is this week better than last week" is the question a weekly summary actually asks.
9. **Shipped — read and update a site with `PATCH`.** `gcli site get <id>` prints the list fields plus `parent`, `cname`, and `received_data`. `gcli site update <id> --link-domain URL` sends only `link_domain` with `PATCH`, and never `POST`s or `PUT`s that path, because `POST` replaces the site and blanks omitted fields. *Why:* `link_domain` is write-once today, so fixing a typo means recreating the site.
10. **Shipped — list paths without counts.** `gcli paths <code> [--after ID]` pages `GET /api/v0/paths` (`limit=200`, `after` a path id), follows `more` up to 100 requests with the same 429 behavior as stats, and prints rows or `{"paths":[...],"more":bool}`. *Why:* `stats --all` only reports paths with hits in the window, so old paths with no recent traffic are otherwise undiscoverable.

## Later

These are worth doing after Next. They are still one client, still the standard library.

**Drill into one browser, system, or referrer.** `GET /api/v0/stats/{page}/{id}` returns the detail rows. The documented pages for that route are `browsers`, `systems`, `locations`, `sizes`, `campaigns`, and `toprefs`. `languages` is not in that list. `gcli stats <code> --with browsers --id Firefox` reuses the breakdown row's string `id`. For `sizes` that id is one of `phone`, `tablet`, `desktop`, `desktophd`, or `unknown`.

**Record pageviews explicitly.** `POST /api/v0/count` accepts up to 500 hits, returns 202, and by default rejects a hit with neither a session nor a user-agent and IP. `gcli count <code>` is for a server-side or feed hit, not for replacing the snippet. Default the body to `no_sessions: true` so the command does not require an IP or a User-Agent. Read a batch from stdin, cap it at 500 per request, and do not log the body. Require the `count` permission `whoami` already prints.

**JSON export.** The export API also accepts `format: json` and `start_from_day`. Add `--format json` once CSV resume is proven. Treat that file as sensitive in the same way as the CSV.

**More than one account, without a token flag.** The config format rejects unknown keys, so a profile has to stay valid for today's `token=` and `url=` file. A named section selected by `--profile` keeps the secret in the file. `GOATCOUNTER_TOKEN` still overrides the selected section's token. Add `GOATCOUNTER_URL` between `--url` and the file's `url=`, matching "flag, then environment, then file, then `https://<code>.goatcounter.com`".

**Refuse a world-readable config file on Windows.** The Unix mode check has no Windows equivalent today. Refuse an ACL that lets other users read the file, analogous to the `0600` rule.

**Shell completion.** `gcli completion bash|zsh|fish|powershell` writes a completion script to stdout, generated from the command list in the binary.

## Boundaries

The CLI prints text and JSON for a person or an agent. GoatCounter's own `goatcounter dashboard` command remains the terminal dashboard.

Browser pageviews keep going through the snippet. `count`, when it exists, runs only because someone invoked it.

The token stays out of arguments, URLs, and log lines. Error text keeps the `[redacted]` replacement.

Tests stay on `httptest`.

The module stays on the standard library, with `CGO_ENABLED=0`.

User settings, email reports, and dashboard widget layout stay in the GoatCounter UI.

A truncated list stays truncated in the output (`more_pages`, `more_referrers`, or a breakdown's `more`, or the full list only after `--all`). The CLI does not fill missing days or missing rows.
