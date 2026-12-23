# gcli

`gcli` is a small command-line client for the [GoatCounter API](https://www.goatcounter.com/help/api), rebuilt in [Blood](https://github.com/anomalyco/blood). It lists, creates, reads, and updates sites, prints the tracking snippet, reads visitor totals, and downloads a CSV export.

## Install

### GitHub release

Download the archive for your OS and architecture from [GitHub Releases](https://github.com/WillCraig/goatcounter-cli/releases) (`darwin` or `linux`; `amd64` or `arm64`). Put `gcli` on your `PATH`.

Releases are published by manually dispatching the release workflow with a `v*` tag (see [Releasing](#releasing)); pushing a tag alone does not publish anything.

### Shell script (macOS and Linux)

The script does not use sudo. It installs to `~/.local/bin` unless `GCLI_INSTALL_DIR` is set, and it checks the release checksum.

```sh
curl -fsSL https://raw.githubusercontent.com/WillCraig/goatcounter-cli/main/install.sh | sh
```

Pin a version with `GCLI_VERSION=v0.1.28`.

### From source

You need the Blood toolchain (`0.0.19` verified; `blood` on `PATH`), Bun, and Clang 16+. Then:

```sh
bun scripts/build.ts -o gcli
install -m 755 gcli ~/.local/bin/gcli
```

`gcli --version` prints `MAJOR.MINOR.PATCH` (see `AGENTS.md`). The build script stamps the git-derived version into the binary; a plain `blood run` or `blood build` without the script prints `0.1.0+unknown`.

## Configure

Create an API key in GoatCounter (`username menu → API`). The token is read from the environment or from a config file. It is not accepted as a flag.

```sh
export GOATCOUNTER_TOKEN=your-token
```

Or store it in the config file, mode `0600`:

```text
# ~/.config/goatcounter/config
# Windows: %APPDATA%\goatcounter\config
token=your-token

# Optional. Set this for a self-hosted GoatCounter.
# On goatcounter.com, leave it unset if you have more than one site.
# url=https://stats.example.com
```

```sh
chmod 0600 ~/.config/goatcounter/config
```

`GOATCOUNTER_TOKEN` overrides `token=` in the file. `gcli` refuses a Unix config file that is readable by group or other.

`--url` overrides `url=` in the file. A trailing `/api/v0` is accepted and removed. Do not put a username, password, or token in the URL.

Host selection:

1. `--url`
2. `url=` in the config file
3. `https://<code>.goatcounter.com` for commands that take a site code

`sites`, `whoami`, `site create`, `site get`, and `site update` have no code of their own. Point them at an existing site (`--url https://yoursite.goatcounter.com`) or at the self-hosted origin. The API is served by a site, not by `https://goatcounter.com`.

`whoami` calls `GET /api/v0/me` and prints the token name, the site ids on that token, and its permissions (`count`, `export`, `site-read`, `site-create`, `site-update`, `stats`, then any other set bit as an integer). The account email and the rest of the user object are left out. 401 and 403 exit 3.

`site get <id>` calls `GET /api/v0/sites/{id}` and prints `id`, `code`, `dashboard`, `link_domain`, `parent`, `cname`, and `received_data`. JSON is `{"site": {...}}` with those fields; `parent` and `cname` are null when the API does not set them. A non-positive or non-integer `<id>` is a usage error (exit 2) before any request. `site update <id> --link-domain URL` calls `PATCH /api/v0/sites/{id}` with a JSON body containing only `link_domain`; it never uses `POST` or `PUT`, which replace the site and blank omitted fields. `--link-domain` is required and must be an `http` or `https` URL with a host; missing or invalid values are a usage error (exit 2) before any request. Both commands use the configured origin (`--url`, then `url=` in the config file; there is no goatcounter.com fallback), inherit the redirect, 429, and token-redaction behavior of the API client, and exit 3 on 401 or 403.

## Usage

```text
gcli [--json] [--url URL] <command>
```

```text
gcli --url https://yoursite.goatcounter.com sites
gcli --url https://yoursite.goatcounter.com whoami
gcli --url https://yoursite.goatcounter.com site create myblog --link-domain https://example.com
gcli --url https://yoursite.goatcounter.com site get 2
gcli --url https://yoursite.goatcounter.com site update 2 --link-domain https://example.com
gcli snippet myblog
gcli stats myblog --from 2026-11-01 --to 2026-11-07 --top 10
gcli stats myblog --from 2026-11-08 --to 2026-11-14 --previous
gcli paths myblog
gcli export myblog --out hits.csv
```

`--json` prints one JSON document on stdout. Errors are a JSON object on stderr (`error`, `exit_code`).

`snippet` does not call the network and does not need a token. On goatcounter.com the script loads `count.js` from `gc.zgo.at`. With a self-hosted `--url`, it loads `count.js` from that origin. `--url` skips the config file. Without `--url`, a missing file, an unset home directory, or a config file readable by group or other falls back to `https://<code>.goatcounter.com`. A mode `0600` file still supplies `url=`.

`stats` prints GoatCounter's visitor total (GoatCounter counts visitors, not every raw page load), `utc visitors` (`total_utc`), one line per day from the API series (`day`, then that day's `daily` count, unchanged), the top pages from `/api/v0/stats/hits`, and the top referrers from `/api/v0/stats/toprefs`. Text referrers include `ref_scheme` when the API sends it. JSON adds `by_day` on the document and `by_day` plus `max` on each page, using the API's day field names. Hourly counts stay in JSON. Dates are inclusive UTC days (`YYYY-MM-DD`). Omitted dates use the API default of about the last 7 days. If both dates are set, `--from` after `--to` is a usage error (exit 2) before any request; equal dates are one valid UTC day. `--previous` requires both `--from` and `--to` (exit 2 before any request otherwise). It makes one extra `GET /api/v0/stats/total` call for the equal-length UTC window immediately before `--from` (same `start`/`end` values, with `--path` applied), with no hits, referrers, or breakdown calls for that window. Without `--previous` the requests are unchanged. JSON adds a top-level `previous` object with `from`, `to`, `total`, `total_events`, and `total_utc` only when the flag is set. Text prints the previous window's date range and its visitors, events, and utc visitors below the current totals. `--top` is 1 to 100 and defaults to 10. `--all` collects every row instead: hits page with `exclude_paths` at `limit=100`, and breakdowns and path referrers page with `offset`. It cannot be combined with `--top`. `sizes` is not paged. A list that is still incomplete after 100 pages keeps `more` true, and text omits the raise `--top` hint. The total, hits, and referrer calls still run first, and nothing is written until every stats call succeeds. `--path` limits totals, pages, and any `--with` breakdown to one path string, which has to match the `path` field already printed. Referrers then come from that path instead of the site-wide list. A path with no visitors exits 0 and does not invent a path id. `--with` adds serial calls for a comma-separated subset of `browsers`, `systems`, `locations`, `languages`, `sizes`, and `campaigns`. `toprefs` is rejected because referrers are already fetched. `sizes` is printed as the buckets the API returns. JSON puts those pages under `breakdowns`. A 429 waits for `X-Rate-Limit-Reset` seconds (one second when the header is missing) and retries that call twice. A reset above 30 seconds fails. A 414 stops `--all` immediately with the `exclude_paths` request-line cause and suggests `--top`, a narrower date range, or a higher proxy limit. Chunking `exclude_paths` is not a substitute for paging because every prior path id must be excluded for the API to return the next rows.

`paths` lists paths without counts from `GET /api/v0/paths`, with `limit=200`. `--after N` starts at a positive path id (exit 2 before any request for anything else) and is omitted on the first call without it. While the API returns `more`, the next call sends `after` set to the last returned path id, capped at 100 requests; a page with no rows also stops instead of looping. Text prints one row per path with `id`, `path`, title when non-empty, and `(event)` for events, or `no paths` when the list is empty. JSON is `{"paths":[{"id":...,"path":...,"title":...,"event":...}],"more":bool}`, with `paths` as `[]` when empty; `more` is true only when the 100-request cap left rows unread. A missing token exits 3 before any request, 401 and 403 exit 3, and 429 retries, redirect handling, and token redaction match the rest of the CLI.

`export` starts a CSV export, waits until `finished_at` is set, and downloads it. `export <code> --id N` resumes that export and does not start another. `export <code> --start-from-hit-id N` posts `start_from_hit_id` so the next file continues after that hit; it cannot be combined with `--id`. JSON includes `last_hit_id` when the API sends it. A timeout names the export id and the command `gcli export <code> --id N`. If the file has been deleted, the command exits 1 and does not start a replacement.

GoatCounter gzips the file; `gcli` decompresses it. Without `--out` the CSV is written to stdout and status lines go to stderr. With `--out` the CSV is written to a temporary file in the same directory and renamed into place when the download finishes; the file mode is `0600`. `--json` without `--out` embeds the CSV and keeps the 32 MiB cap. A streamed download does not use that cap, and the download request has its own 5 minute timeout. A new export can be started about once an hour. GoatCounter keeps the file for about 24 hours. Individual pageviews are included only when that site setting is enabled.

### Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Success |
| 1 | The API request failed, or the network failed |
| 2 | The command line is wrong |
| 3 | No token, the config file is readable by others, or the API returned 401 or 403 |

## Privacy

GoatCounter is built to avoid personal data. The public policy is [goatcounter.com/help/privacy](https://www.goatcounter.com/help/privacy). In short, the analytics store aggregate counts (browser, system, coarse location, language, screen width, path, referrer). They do not store IP addresses, the full User-Agent, or a tracker cookie. A random session id is kept in memory for up to eight hours. Collection of individual pageviews is off unless you turn it on, and a CSV export of those rows is what `gcli export` downloads.

`gcli` sends the API token only in the `Authorization` header to the host you configured. It does not put the token in arguments, URLs, or log lines. If an API error body contains the token, the token is replaced with `[redacted]` before printing. Redirects to a different host are refused, so the token is not forwarded.

The tracking snippet is a pageview beacon to your GoatCounter site. Put it only on pages you mean to measure, and mention GoatCounter on the site's privacy page.

## Development

```sh
blood check
blood lint
blood test
bun scripts/build.ts -o gcli
bun test scripts/version.test.ts
bun scripts/version.ts --check --check-built
```

The Blood tests use an in-memory `http.Client.Stub`, memory filesystem, and captured stdio; they do not call goatcounter.com.

CI runs `blood check`, `blood lint`, `blood test`, the stamped Blood build, the version script tests, and a built-binary version check on `ubuntu-latest`. The release workflow runs when manually dispatched with a `v*` tag and builds native or cross-compiled Blood binaries for macOS and Linux (arm64 and amd64), publishing `gcli_<version>_<os>_<arch>.tar.gz` archives and `checksums.txt`. The workflow then smoke-tests `install.sh` on Ubuntu and macOS.

## Releasing

Publishing a release is manual: dispatch `.github/workflows/release.yml` with the `v*` tag to release. CI creates per-commit tags on `main` automatically, but a pushed tag never publishes a release by itself. The workflow verifies the computed version matches the tag, builds the macOS and Linux archives plus `checksums.txt`, publishes the GitHub release, and then runs `./install.sh` from that tag and checks the installed binary's `--version` against the tag.
