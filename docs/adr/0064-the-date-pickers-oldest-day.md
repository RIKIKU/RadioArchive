---
status: accepted (2026-11-30, by the implementer; protocol choices are delegated)
---

# 64. The date pickers' oldest day: the catalogue's `retention_days`

Date: 2026-11-30

ArchiveUx's `DateRange` lets a month or a year be picked from its title's grids only between its `firstPage` and `lastPage`: the first and last days with records. Recent calls and the Audit log gave it neither, so every month and year was greyed out ([#203](https://github.com/RIKIKU/RadioArchive/issues/203)). Both pages now give `lastPage` as today on the deployment's clock, and `firstPage` as the oldest day anything they show can still be on.

| Part | Choice |
|---|---|
| **The Audit log** | The audit log's retention (`GET /api/v1/admin/audit/retention`, which the page already reads for "Entries are kept for N days"): today less that many days, and one more |
| **Recent calls** | The recordings' retention, from the catalogue's new `retention_days`: today less that many days, and one more |
| **The extra day** | Retention deletes a thing at the first nightly run after it's `days` old ([ADR 0005](0005-retention.md)), so the oldest kept can be up to a day older |
| **Not known** | No `retention_days` (a server without the retention job), or no audit period yet: `firstPage` is today, so this year's months up to this one can be picked |
| **The helper** | `web/src/lib/kept.ts`'s `keptPages(days, timeZone)`, for both pages |
| **The 31-day rule** | Untouched: the grids choose which month the days show; a range over 31 days is still refused as before (R73) |
| **Tests** | `TestIntegrationRetentionSetting` (the catalogue gives the period and follows a change); `tests/recent.spec.ts` and `tests/audit.spec.ts` open the month grid, pick last month and a day in it (`tests/calendar.ts`) |

## Why the retention, not the oldest call

The oldest public call would say exactly where the archive starts, but it costs a query on every catalogue read (or a cache to keep right as calls come and go), and low disk deleting early moves it. `DateRange` only greys whole years out, so a day's difference changes nothing a listener sees. The period is a settings read, and it is already public: every call's `deletes_at` says it to within a day ([ADR 0018](0018-the-download-basket-its-stored-form-the-countdown-and-new-since-last-time.md), consequence 4). A new endpoint for one number wasn't worth it; the catalogue is what every page, and the app, already reads first.

## Consequences

- The catalogue reads the retention setting on each request; its cached body is encoded again when the period changes, so a change shows at once.
- The Android app's range calendar can use `retention_days` the same way.
- Low disk can delete recordings sooner than the period (R88): a month the grid offers may then have no calls, which the search says as it does for any empty range.
