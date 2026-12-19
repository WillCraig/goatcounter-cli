# API wire-format fixtures

These payloads are **schema-derived, not recorded from a live GoatCounter
instance**. They were written from the public OpenAPI 2.0 document at
<https://www.goatcounter.com/api.json> (retrieved 2026-12-19; `info.version`
`0.1`) and the GoatCounter API documentation. They exist so the decoder tests
fail if the CLI's struct fields or JSON tags drift away from the documented
wire format.

Every value is synthetic and neutral. There are no credentials, bearer
headers, API token values, real user emails, real site IDs/codes/domains,
export hashes, IP addresses, or session IDs. Placeholder domains use the
reserved `example` / `example.invalid` names. The `user` object in `me.json`
is a synthetic extra field included to show that the CLI ignores it.

## Files

| Fixture | Endpoint | Decodes into | Fields pinned |
| --- | --- | --- | --- |
| `stats_total.json` | `GET /api/v0/stats/total` | `Total` | `total`, `total_events`, `total_utc`, `stats[].day`, `hourly`, `daily`, `weekly`, `monthly` |
| `stats_hits.json` | `GET /api/v0/stats/hits` | `HitsPage` | `hits[]` (`count`, `path_id`, `path`, `event`, `title`, `max`, `stats`), `total`, `more` |
| `stats_toprefs.json` | `GET /api/v0/stats/toprefs` | `RefsPage` | `stats[]` (`name`, `count`, `ref_scheme`), `more` |
| `stats_hits_path_refs.json` | `GET /api/v0/stats/hits/{path_id}` | `RefsPage` (mapped from `refs`) | `refs[]` (`name`, `count`, `ref_scheme`), `more` |
| `stats_browsers.json` | `GET /api/v0/stats/{page}` | `StatPage` | `stats[]` (`id` present and absent, `name`, `count`), `more` |
| `paths.json` | `GET /api/v0/paths` | `PathsPage` | `paths[]` (`id`, `path`, `title`, `event`), `more` |
| `export_finished.json` | `GET /api/v0/export/{id}` | `Export` | `id`, `format`, `finished_at`, `num_rows`, `last_hit_id` |
| `export_failed.json` | `GET /api/v0/export/{id}` | `Export` | same as above plus `error` |
| `me.json` | `GET /api/v0/me` | outer `token` object into `TokenInfo` | `token.name`, `token.permissions`, `token.sites`; extra `user` ignored |
| `sites.json` | `GET /api/v0/sites` | outer `sites` array into `[]Site` | `id`, `parent`, `code`, `cname`, `link_domain`, `received_data` |

## Limits

Because these payloads come from the specification rather than a live
response, they catch struct/tag and output regressions but cannot detect a
server that disagrees with its own specification. Replacing or augmenting
them with captured responses requires access to a GoatCounter instance and
credentials, and should keep the same redaction (no secrets or personal
data) and provenance notes.
