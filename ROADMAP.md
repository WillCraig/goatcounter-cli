# Roadmap

`gcli` is a dependency-free client for the GoatCounter API. It lists and creates sites, prints the tracking snippet, reads visitor totals, and downloads a CSV export. Release builds set `CGO_ENABLED=0`. The module (`github.com/WillCraig/goatcounter-cli`, Go 1.22) imports only the standard library.

This plan keeps that shape. Shipped means the behavior in this repository today. Next is the build order. Later is real follow-on work. Boundaries are the decisions that keep the tool small.

Two contracts new work has to keep:

- The token stays in `GOATCOUNTER_TOKEN` or `token=` in the config file. `--token` is a usage error.
- `--json` is additive. `skill/SKILL.md` tells an agent to pass `--json` and to quote only returned fields. New keys are fine. Renaming `total`, `total_events`, `total_utc`, `pages`, `referrers`, `more_pages`, `more_referrers`, `site.code`, `site.dashboard`, or `script` is a break.

GoatCounter's API is the unversioned `/api/v0` described at [goatcounter.com/help/api](https://www.goatcounter.com/help/api) and [goatcounter.com/api.html](https://www.goatcounter.com/api.html). The rate limit there is 4 requests per second, reported in `X-Rate-Limit-Limit`, `X-Rate-Limit-Remaining`, and `X-Rate-Limit-Reset` (seconds until reset).

## Shipped

### Commands

Global flags are `--json`, `--url`, `--help`, and `--version`. Flags may appear before or after the command. A usage error, `--help`, and `--version` return before the config file is read. `--version` prints the `Version` variable, which is `dev` unless GoReleaser sets `-X` from the tag. Once parsing succeeds, every command, including `snippet`, calls `config.Load`.

| Command | Behavior |
| --- | --- |
| `sites` | `GET /api/v0/sites`. Text rows are `id`, `code`, `dashboard`, `link_domain`. An empty list prints `no sites`. JSON is `{"sites":[...]}` with `cname` and `dashboard` as well. |
| `site create <code> [--link-domain URL]` | `PUT /api/v0/sites` with `code` and, when the flag is set, `link_domain`. The code is a lowercase hostname label, 2–50 characters. `--link-domain` has to be an `http` or `https` URL. |
| `snippet <code>` | Prints the `count.js` script tag. No token and no HTTP request. On `goatcounter.com` or `*.goatcounter.com` the script source is `//gc.zgo.at/count.js`. On any other origin it is `{origin}/count.js`. The count URL is `{origin}/count`. |
| `stats <code> [--from YYYY-MM-DD] [--to YYYY-MM-DD] [--top N]` | Three calls, in order, and nothing is written to stdout until all three succeed: `GET /api/v0/stats/total`, `GET /api/v0/stats/hits`, `GET /api/v0/stats/toprefs`. |
| `export <code> [--out FILE]` | `POST /api/v0/export` with `{"format":"csv"}`, poll `GET /api/v0/export/{id}` until `finished_at` is set, then `GET /api/v0/export/{id}/download`. Gzip bodies are decompressed. |

`stats` sends `start` and `end` as RFC3339. `--from` is `00:00:00Z` on that day. `--to` is `23:59:59Z` on that day. Omitted dates omit the query parameter, and GoatCounter then uses its own default of about the last 7 days. `--top` is sent as `limit`, defaults to 10, and must be 1–100.

Text stats print the site code, the origin, the date range when one was set, `visitors:` (`total`), `events:` (`total_events`), pages (`count`, path, title, and `(event)` when `event` is true), and referrer names. `visitors:` is GoatCounter's visitor total, which the README already distinguishes from a raw page-load count. `more` prints `more pages exist; raise --top` or the same line for referrers. JSON also includes `total_utc`, `path_id` on each page, `ref_scheme` on each referrer (GoatCounter's documented values are `h`, `g`, `c`, and `o`), `more_pages`, and `more_referrers`.

GoatCounter's hit object also has `max` and a per-day `stats` array, and the total object has that same `stats` array (`day`, `hourly`, `daily`, and sometimes `weekly` and `monthly`). `Hit` and `Total` have no fields for them, so `encoding/json` discards them. `HitsPage.Total` (visitors in that response's rows, which is separate from the site-wide `total`) is stored on the client struct and left out of the CLI document. `Site.Parent` is stored on the client struct and left out of `siteRow`. Text mode also leaves out `total_utc`, `path_id`, and `ref_scheme`.

`export` polls every second and gives up after 5 minutes (`PollInterval`, `PollTimeout`). The error includes the export id (`export %d still running after %s`). There is no flag to resume that id, so the next invocation POSTs again. GoatCounter allows a new export about once an hour; the CLI does not track the hour itself. Status lines go to stderr: `export %d started`, `waiting for export %d` when the first response is unfinished, then a byte count. `--json` suppresses those status lines. Without `--out`, plain text writes the CSV to stdout, and `--json` puts it in a `csv` string. With `--out`, the file mode is `0600`. The JSON result always has `id`, `code`, `format` (`csv`), and `bytes`, plus `path` when `--out` is set and `num_rows` when the API sent it. The result leaves out `last_hit_id`, even though `Export` parses it. The POST body is only `{"format":"csv"}`, so it cannot carry `start_from_hit_id`.

`do` rejects a response body over 32 MiB. A gzip export is checked again after decompression, at the same cap. The CLI HTTP client timeout is 2 minutes, including the download. Redirects stop after 5 hops. A redirect whose host differs from the original request is refused, including a subdomain, so the bearer token is not sent on that hop.

### Credentials, hosts, and safety

The config file is `~/.config/goatcounter/config`, or `%APPDATA%\goatcounter\config` on Windows. `XDG_CONFIG_HOME` is not read. Keys are `token` and `url` only; any other key is an error. A missing file is success. `GOATCOUNTER_TOKEN` overrides `token=`. There is no `GOATCOUNTER_URL`; the origin is `--url`, then `url=` in the file, then `https://<code>.goatcounter.com` for commands that have a code.

`sites` and `site create` have no code of their own. They fail with a usage error until `--url` or `url=` names an existing site or a self-hosted origin. GoatCounter serves the API from a site, not from `https://goatcounter.com`.

On Unix, a config file whose mode is readable by group or other is refused (exit 3) and the error tells the user to `chmod 0600`. That check runs for every command that loads config, including offline `snippet`. Windows does not check the ACL. A missing `HOME` (or `APPDATA` on Windows) fails while resolving the path and exits 1.

Exit codes are 0 success, 1 API or network failure, 2 bad command line, 3 missing token, loose Unix config mode, or HTTP 401 or 403. `--json` errors are one object on stderr, `error` and `exit_code`. The token is replaced with `[redacted]` in error text when it is at least 8 characters. The user agent is `gcli/<version>`. URLs with a username or password are rejected. A trailing `/api/v0` or `/api` on `--url` is stripped; any other path is a usage error.

`snippet` and the hosted dashboard link treat `goatcounter.com` and `*.goatcounter.com` as the hosted service. A `cname` on a site, when set, becomes the dashboard URL (with `https://` added when the value has no scheme). Otherwise a hosted API base becomes `https://<code>.goatcounter.com`, and a self-hosted base stays the API origin.

Tests use `net/http/httptest`. They do not call goatcounter.com. CI runs `go vet` and `go test` on `ubuntu-latest` and `windows-latest` with `go-version: stable`.

### Distribution

`install.sh` supports macOS and Linux, `amd64` and `arm64`. It does not use sudo. It installs to `~/.local/bin` unless `GCLI_INSTALL_DIR` is set, and it checks the archive against `checksums.txt`. `GCLI_VERSION` pins a tag. GoReleaser (`.goreleaser.yaml`) builds those same OS/arch pairs plus Windows, wraps macOS and Linux as `.tar.gz` and Windows as `.zip`, and writes `checksums.txt`. The release workflow runs on a `v*` tag and passes `GITHUB_TOKEN` only.

There is no `v*` tag on `origin`, so there is no GitHub release archive for `install.sh` to download. `go install github.com/WillCraig/goatcounter-cli/cmd/gcli@latest` builds from the module source and does not apply the GoReleaser `-X` flag, so `--version` prints `dev`. A local `go build` does the same.

GoReleaser is configured to publish a Homebrew formula and a Scoop manifest to `WillCraig/homebrew-tap`. That repository does not exist. The workflow's `GITHUB_TOKEN` is the token the README already describes as able to publish a release of this repo only.

### Agent skill

`skill/SKILL.md` is the agent workflow for this CLI: install from the README's sources, create a site against an existing origin, insert `script` once, mention GoatCounter on an existing privacy page, and summarize a week from `total`, `total_events`, `pages`, and `referrers`. It tells the agent to say when `more_pages` or `more_referrers` is true, and to avoid committing an export because the CSV can contain session ids and referrer URLs. The skill is a file in this repo. The Homebrew formula's `bin.install "gcli"` and `install.sh` install the binary only.

## Next

Build in this order. Each item leaves the current JSON keys in place.

### 1. Show the daily series the API already returns

`GET /api/v0/stats/total` returns a `stats` array of days. `GET /api/v0/stats/hits` returns `max` and the same kind of `stats` array on each path. GoatCounter's `HitListStat` is `day`, `hourly` (24 integers), `daily`, and `weekly` / `monthly` when those are non-zero. `gcli stats` throws that away, so a weekly read can report one visitor total and cannot say which day moved.

Map that array to a new `by_day` key on the stats document, and to `by_day` plus `max` on each page. Use the API's field names inside each day object. Print `day` exactly as returned. The request range stays the UTC `start` / `end` the CLI already sends; do not shift the buckets in the client to force them onto UTC days.

Text keeps `visitors:` and `events:`, adds `utc visitors:` for `total_utc` (GoatCounter documents `total_utc` as the denominator for browser and system tables), and prints one `day  daily` line per day. Leave `hourly` in JSON only.

This is the same three responses. Decoding the extra fields adds no request. Keep today's write rule: stdout stays empty until every call has succeeded.

### 2. Add the breakdowns GoatCounter stores

The README's privacy summary names the aggregate dimensions beyond path and referrer: browser, system, coarse location, language, and screen width. GoatCounter exposes them as `GET /api/v0/stats/{page}` where `{page}` is `browsers`, `systems`, `locations`, `languages`, `sizes`, plus `campaigns`. `toprefs` is already the referrers section. The official dashboard reads this same list. `gcli` never calls it.

Add `--with`, a comma-separated subset of those six names. Without `--with`, `stats` stays three requests. `toprefs` in the list is a usage error, because referrers are already fetched. Each name is one serial `GET /api/v0/stats/{page}` with the same `start`, `end`, and `limit` as the other calls.

JSON gains `breakdowns`, an object keyed by page name:

```json
"breakdowns": {
  "browsers": {
    "rows": [{"id": "Firefox", "name": "Firefox", "count": 4}],
    "more": false
  }
}
```

`id` is a string. GoatCounter's hit stat uses it as the key for the detail route, and the API fills an empty `id` with `name` before responding. Omit `id` when the payload has none. Text adds a section per page in the same count-then-name layout as referrers. When `name` is empty, print `id`. Add a `more` line when `more` is true. When `total_utc` is non-zero, text may print the percentage of `total_utc` next to the count. When it is zero, print the count only.

`sizes` is the exception inside this list. The current GoatCounter handler ignores `limit` and `offset` for that page and returns five device buckets, `phone`, `tablet`, `desktop`, `desktophd`, and `unknown`. `--top` does not trim them. `--all` does not page them. Print the buckets the API returns.

Also print `ref_scheme` on text referrers. The JSON already has it.

Stay serial. Nine fast calls (the current three plus six breakdowns) can cross 4 requests per second. On HTTP 429, sleep for `X-Rate-Limit-Reset` seconds and retry that call, up to two retries. If the header is missing, sleep one second. If the header is greater than 30 seconds, fail with exit 1 and include the reset value in the error. Apply the same retry to every API call, including export polls. Do not send the next stats call in parallel.

### 3. Filter stats to one path

`path_id` is already on each JSON page and no command reads it. Site-wide `toprefs` cannot answer "who sent people to this post?" GoatCounter's filter is `include_paths` plus `path_by_name` on totals, hits, and the `{page}` stats. `GET /api/v0/stats/hits/{path_id}` is the referrer list for that path. It is a different call from site-wide `toprefs`.

`gcli stats <code> --path /posts/hello` (one path):

- Send `path_by_name=true` and `include_paths` set to that string on `total`, `hits`, and any `--with` page.
- Pass the string through unchanged. GoatCounter stores paths in the encoded form `stats` already prints. Help text should say the value has to match that `path` field.
- Take `path_id` from the hits row and call `GET /api/v0/stats/hits/{path_id}` with the same `start`, `end`, and `limit`. That response is `{"refs":[...],"more":...}`, which is a different JSON key from site-wide `toprefs` (`stats`). Map `refs` onto the existing `referrers` field (`name`, `count`, `ref_scheme`). Do not also print site-wide `toprefs` in that mode, and do not add a `refs` key.
- Zero rows and exit 0 means the path had no visitors in the range. Do not invent a `path_id`.

### 4. Read rows past the first hundred

`--top` cannot exceed 100, and 100 is also GoatCounter's maximum `limit` on these endpoints. The hint `raise --top` is a dead end once the cap is reached. Hits do not take `offset`. Their pagination parameter is `exclude_paths`: the path IDs already returned. The `{page}` stats endpoints and `GET /api/v0/stats/hits/{path_id}` take `offset`.

`gcli stats <code> --all` repeats a call until `more` is false.

- Hits: `limit=100`, then the same call with `exclude_paths` set to every `path_id` already collected.
- Breakdowns and path referrers: `offset` is a SQL row offset, the number of rows already collected for that endpoint. Skip `sizes`, which ignores `offset`.
- Honor the 429 behavior from item 2. Stay serial.
- Text prints every collected row and does not print the "raise --top" hint. JSON sets `more_pages`, `more_referrers`, and each breakdown `more` from the last page.
- `--all` and `--top` together are a usage error.
- Stop after 100 pages on one endpoint and leave that endpoint's `more` true. A `more` flag that never clears must not loop forever. 100 pages at the API's limit of 100 rows is 10,000 rows.
- The hits payload's `total` is the visitor count of the rows in that response. The client already stores it on `HitsPage` and the CLI leaves it out of the document. Use the summed row counts as the number of rows shown. Do not add another JSON field named `total`.

### 5. Resume an export, and continue from the last hit

Export is the one command that writes a file and then cannot get back to it. The client can already `GetExport` and `DownloadExport`, and it already parses `last_hit_id`. The CLI always POSTs, never sends `start_from_hit_id`, and never prints `last_hit_id`. GoatCounter keeps the file for about 24 hours, then the download fails. A timeout at 5 minutes plus the hourly create limit means a slow export is stuck until a new POST is allowed.

- `gcli export <code> --id N` polls and downloads that id. It does not POST.
- `gcli export <code> --start-from-hit-id N` POSTs `{"format":"csv","start_from_hit_id":N}`.
- `--id` together with `--start-from-hit-id` is a usage error.
- JSON gains `last_hit_id` when the API sends it.
- On timeout, the error keeps the id and includes the resume command `gcli export <code> --id N`.
- When the download fails because the file is gone, exit 1, name the id, and leave the replacement POST to an explicit command.
- Stream the CSV to stdout and to `--out`. Write `--out` to a temporary file in the same directory, mode `0600`, and rename it into place only after the download finishes. Remove the temporary file on failure.
- Lift the 32 MiB in-memory cap for that streamed download. Keep the cap for `--json` without `--out`, which still embeds `csv`, and keep it for JSON API bodies.
- Give the download request its own 5 minute timeout, starting when the download starts. The poll deadline stays 5 minutes from the POST or from the start of `--id`. Today's parent context is `PollTimeout` plus 2 minutes and starts before the poll, so a poll that runs most of those 5 minutes leaves about 2 minutes for the download. The download needs its own timer.
- Leave the 2 minute timeout on stats, sites, and export status calls.
- Status lines stay on stderr and stay free of CSV rows. The file can contain session ids; the skill's warning stands.

### 6. Identify the token before creating a site

401, 403, a missing token, and a loose config file all exit 3. `GET /api/v0/me` returns `user` and `token`. The token object has `name`, a `permissions` bitfield, and `sites`. GoatCounter's stored flag values are `count` (2), `export` (4), `site-read` (8), `site-create` (16), `site-update` (32), and `stats` (64). The token secret is tagged `json:"-"` and is absent from the body. The user object includes `email`.

`gcli whoami` uses the same origin rules as `sites` (it needs `--url` or `url=`). Text prints the token name, the site ids on the token, and one permission name per line. JSON is `{"name":"...","sites":[...],"permissions":[...]}`. Decode `token.permissions` as that integer bitfield, in this order: `count`, `export`, `site-read`, `site-create`, `site-update`, `stats`. Those strings are the ones GoatCounter's `FormatPermissions` uses. Append any unknown set bit as its integer. Leave out `user`, including `email`, and leave out the raw response. 401 and 403 stay exit 3.

After the command exists, add a `whoami` step to `skill/SKILL.md` ahead of `site create`, and teach the weekly summary to quote `by_day` and `breakdowns` when those keys are present.

### 7. Make snippet and `--version` match the install paths

- When `Version` is still `dev`, fill it from `runtime/debug.ReadBuildInfo` (`Main.Version`) so `go install` of a tagged module prints that version. A local `go build` may still report `(devel)`. The GoReleaser `-X` value stays the one `--version` prints for a release binary.
- `snippet` with `--url` does not need the config file. Skip `config.Load`. Without `--url`, a missing file or an unset `HOME` falls through to `https://<code>.goatcounter.com`. A group-readable file is not trusted for `url=` either (a loose file could point the snippet at another origin); skip it and use the hosted default. A mode-`0600` file still supplies `url=`.
- The help text says `site create` makes `<code>.goatcounter.com`. The command PUTs to whatever origin was configured, which is also how a self-hosted instance creates a site. Describe both.

### 8. Publish the release the README already describes

No `v*` tag exists, so the GitHub release, `install.sh`, Homebrew, and Scoop have nothing to install. `WillCraig/homebrew-tap` does not exist, and `.goreleaser.yaml` points the formula and the Scoop manifest at it. The release workflow only provides `GITHUB_TOKEN`.

Create the tap repository. Point the brew and scoop stanzas at a token that can push there, and keep `GITHUB_TOKEN` for the release of this repository. The first `v*` tag is what turns `install.sh` and `checksums.txt` into a working install. Until that tag exists, the README's release installs are descriptions of the workflow, not published binaries.

## Later

These are worth doing after Next. They are still one client, still the standard library.

**Read and update a site with PATCH.** `GET /api/v0/sites/{id}` returns the full site. `gcli sites` drops `parent`. `gcli site get <id>` prints the list fields plus `parent`, `cname`, and `received_data` (true once the site has had a pageview). `gcli site update <id> --link-domain URL` sends `PATCH /api/v0/sites/{id}` with only the fields the user set. `POST` on that path replaces the site and blanks omitted fields, so the CLI should not call it. Updating `cname` can use the same PATCH form once `link_domain` is in place.

**List paths without counts.** `GET /api/v0/paths` takes `limit` (1–200) and `after` (a path id). `gcli paths <code> [--after ID]` is how a site with more than the stats top list discovers old paths. Follow `more` with the same 429 behavior as stats.

**Drill into one browser, system, or referrer.** `GET /api/v0/stats/{page}/{id}` returns the detail rows. The documented pages for that route are `browsers`, `systems`, `locations`, `sizes`, `campaigns`, and `toprefs`. `languages` is not in that list. `gcli stats <code> --with browsers --id Firefox` reuses the breakdown row's string `id`. For `sizes` that id is one of `phone`, `tablet`, `desktop`, `desktophd`, or `unknown`.

**Previous window.** When both `--from` and `--to` are set, `--previous` runs the same stats a second time for the window of equal length immediately before `--from`, and prints those totals beside the current ones. Omit the flag and the second call does not happen. Do not synthesize days the API did not return.

**Record pageviews explicitly.** `POST /api/v0/count` accepts up to 500 hits, returns 202, and defaults to rejecting a hit that has neither a session nor a user-agent and IP. `gcli count <code>` is for a server-side or feed hit, not for replacing the snippet. Default the body to `no_sessions: true` so the command does not require an IP or a User-Agent. Read a batch from stdin, cap it at 500 per request, and do not log the body. Require the `count` permission `whoami` already printed. The snippet remains how a browser is counted.

**JSON export.** The export API also accepts `format: json` and `start_from_day`. Add `--format json` once CSV resume works. Treat that file as sensitive in the same way as the CSV.

**More than one account, without a token flag.** The config format rejects unknown keys, so a profile has to stay valid for today's `token=` and `url=` file. A named section selected by `--profile` keeps the secret in the file. `GOATCOUNTER_TOKEN` still overrides the selected section's token. Add `GOATCOUNTER_URL` between `--url` and the file's `url=`, matching "flag, then environment, then file, then `https://<code>.goatcounter.com`".

**Config file locations.** When `XDG_CONFIG_HOME` is set, read `$XDG_CONFIG_HOME/goatcounter/config` and still accept the existing `~/.config/goatcounter/config` when the XDG file is absent. On Windows, refuse a config file that other users can read, analogous to the Unix mode check. `gcli config path` prints the path it would use and does not open the file.

**Shell completion.** `gcli completion bash|zsh|fish|powershell` writes a completion script to stdout, generated from the command list in the binary.

**Fixtures from the API schema.** Decode recorded `HitList`, `Export`, and `me` payloads in `go test` so a dropped field fails the build. Keep using `httptest`. Do not call goatcounter.com.

**CI covers the platforms GoReleaser builds.** Add `macos-latest` next to the existing Ubuntu and Windows jobs, and pin `go-version` to the version in `go.mod` so `stable` cannot float the compiler past the module.

**One redirect policy.** `cli.defaultHTTP` refuses a redirect whose host differs from the first request, including a subdomain. `api.Client` with a nil `HTTP` field uses `http.DefaultClient`, which follows that hop. Go's default client strips `Authorization` on the way to an unrelated host and still sends it to a subdomain. The CLI always sets `HTTP` today. The package default should refuse the hop the same way.

## Boundaries

The CLI prints text and JSON for a person or an agent. GoatCounter's own `goatcounter dashboard` command remains the terminal dashboard.

Browser pageviews keep going through the snippet. `count`, when it exists, runs only because someone invoked it.

The token stays out of arguments, URLs, and log lines. Error text keeps the `[redacted]` replacement.

Tests stay on `httptest`.

The module stays on the standard library, with `CGO_ENABLED=0`.

User settings, email reports, and dashboard widget layout stay in the GoatCounter UI.

A truncated list stays truncated in the output (`more: true`, or the full list only after `--all`). The CLI does not fill missing days or missing rows.
