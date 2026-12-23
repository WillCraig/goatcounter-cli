# Roadmap

`gcli` is the Blood client for the GoatCounter API. It keeps the JSON and text contracts in `skill/SKILL.md`: the token stays in `GOATCOUNTER_TOKEN` or `token=` in the config file, `--json` is additive, and the existing field names (`total`, `total_events`, `total_utc`, `by_day`, `pages`, `max`, `path_id`, `referrers`, `ref_scheme`, `more_pages`, `more_referrers`, `breakdowns`, `site.code`, `site.dashboard`, `script`) do not change.

## Shipped

- Blood rewrite: argument parsing, config loading (mode `0600`), strict host/origin validation, token redaction, same-host redirects, 429 retries, the 32 MiB JSON cap, and gzip export downloads.
- Commands: `sites`, `whoami`, `site create|get|update`, `snippet`, `paths` paging, `stats` (daily series, `--path`, `--with`, `--all`, `--previous`), and `export` (polling, resume by `--id`, `--start-from-hit-id`, atomic `0600` output).
- Offline Blood tests covering parsing, config, API errors, retries, redirects, stats paging, and exports.
- Git-derived version stamping through `bun scripts/build.ts`; plain builds report `0.1.0+unknown`.

## Next

- Publish the first Blood-built macOS/Linux release and verify `install.sh` smoke tests on both platforms.
- Keep `blood check`, `blood lint`, and `blood test` green in CI.
- The Blood HTTP/TLS stack is pre-alpha and unaudited; review it before relying on `gcli` for sensitive tokens in production.
