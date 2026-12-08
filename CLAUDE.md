# ha_app_grafana

Home Assistant add-on: Grafana OSS hardened behind Ingress (per-user roles via
nginx auth-proxy, no login form, AppArmor profile, recorded terminal). Full
rationale for every departure from Grafana's defaults is in `docs/decisions.md`
(append-only log, read it before assuming something is arbitrary) and
`docs/security.md`. User-facing changes go in `grafana/CHANGELOG.md` under
`## Unreleased`, promoted to a version heading at release. `grafana/config.yaml`
`version` and `grafana/rootfs/run.sh`'s `APP_VERSION` must always match
(CI's "App config well-formed" check enforces this). Bump both together on
every release-worthy change, since the Supervisor only offers an update when
the version string changes.

## Bundled plugins

Seven Grafana data source plugins are built into the image, source under
`grafana/plugins-src/<name>/`, compiled in dedicated `Dockerfile` stages,
bundled under `/opt/grafana-app/plugins-bundled/`, auto-provisioned from
`config.yaml` options via `.yaml.template` files rendered by `run.sh`:
SolarWinds SWIS, Technitium DNS (+ a Query Logs series reading the "Query
Logs (Sqlite)" DNS app's own API), Music Assistant, Unifi Network, Unifi
Protect, Home Assistant, HA SOC. SWIS's source is vendored in this repo
(from `trooperthorn/SolarWinds_OrionGuides` at a pinned commit) rather than
git-fetched at build time, so that repo's other branches can't break this
build.

## Status (checked 2026-12-07)

The latest release is 2026.09.17.5, a docs-only release. Since then
`main` has taken the Grafana 13.3.1 base image, Go 1.27.4 and Node 26 for
the plugin build stages, and Go module security bumps in every bundled
plugin (merged 2026-11-22). None of those bumped the version, so no
release carries them yet and no live run of them is recorded.

A real Home Assistant installation has run the app under the Supervisor,
with the AppArmor profile enforced, since September 2026. CI's smoke test
is a plain `docker run` with no AppArmor profile and no browser, so the
three fixes below were found only on that installation. What the
repository records about each (`docs/decisions.md`, the 2026-09-17
entries, and `grafana/CHANGELOG.md`):

1. 2026.09.17.2, the `/data` and `/run/grafana-app` chown crash-loop.
   `apparmor.txt` granted only `r` on those two directory entries while
   `run.sh` chowns them, so the app's own profile stopped every start.
   Both are `rw` now. Observed on the installation: its next start got
   past the chown and reached Grafana's database migrations. The profile's
   rules have not changed since.
2. 2026.09.17.3, `unable to open database file (14)`.
   `grafana.ini.template` had `wal = true`, which is not Grafana's default,
   and Grafana 13's unified storage opens a second SQLite connection pool
   to the same `grafana.db`. Now `wal = false`. This was reasoned from
   Grafana 13.2.2's source and external reports of the same error, not
   reproduced. No explicit confirmation is recorded. The installation's
   next report (item 3) had Grafana running with a clean log, which the
   crash on every start would have prevented, but the version it was
   running is not recorded.
3. 2026.09.17.4, the blank Ingress panel. Grafana's `allow_embedding =
   false` sends `X-Frame-Options: deny`, which blocks the same-origin
   iframe every Ingress panel lives in. Grafana now runs with embedding on
   (loopback only) and nginx sends `SAMEORIGIN` unless the
   `allow_embedding` option is on; the smoke test asserts the header. Not
   confirmed on the live installation.

Still unverified on a live Supervisor: the panel rendering after
2026.09.17.4, any AppArmor denial read from the host log (none is
recorded), the terminal, URL plugin installs and the API port, none of
which the repository records being used there, and any successful query
through the bundled data sources. `docs/security.md` keeps the
per-control list. The app is still
`stage: experimental`; the comment above that line in `config.yaml` ties
the marking to a real installation having run it, so whether to promote
it is an open decision for the owner.

If a start fails under the Supervisor, read Settings > System > Logs >
Host in the Home Assistant UI for `DENIED` or `apparmor` lines first.
AppArmor logs a denial under enforce mode as well as complain mode, so
this needs no profile edit and no host shell. See `docs/operations.md`,
"AppArmor denials".
