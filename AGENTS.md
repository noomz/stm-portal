# AGENTS.md

Operating rules for the **stm-portal** repo. This is not the stm client.

The client (`bin/stm`, bash 3.2, zero deps) lives in
[sketchybar-theme-manager](https://github.com/noomz/sketchybar-theme-manager).
Do not add `portal/` there. Do not implement `stm search` / `install <slug>` /
`login` until this API exists and the frozen contract is stable.

Tracking: [sketchybar-theme-manager#7](https://github.com/noomz/sketchybar-theme-manager/issues/7) (API),
[#8](https://github.com/noomz/sketchybar-theme-manager/issues/8) (web).
Do not implement client `search` / `install <slug>` / `login` here.

## What this process is

JSON API + SQLite + a worker that **shells out to pinned `stm lint` (v0.4.0)**,
plus a server-rendered catalog. Listings of author URLs. Not a palette host.

## Hard constraints

1. **Do not reimplement the palette allowlist.** Fetch → write a temp file →
   `stm lint --porcelain`. Fail-closed: lint non-zero is 4xx, not listed.
2. **Pin `stm` at v0.4.0**, not `main`. Startup must refuse a mismatched
   `stm version`. Fetch the script from the tag (`scripts/fetch-stm.sh`).
3. **Every `source_url` in a JSON response is the author's URL.** A lint-ok
   TOML cache is preview-only. Never point `source_url` at a portal-hosted file.
4. **Frozen `/v1` contract — do not drift.** Extra endpoints are allowed
   (`/healthz`, `/v1/auth/…`, `/v1/themes/<slug>/preview`, HTML pages, votes).
   The four client shapes in README.md must stay byte-stable in their fields.
   HTML swatches are rendered from stored listing data, never by fetching the
   author’s file in the browser. Copying `stm install <slug>` must not call
   `POST /v1/stats/install`.
5. **Allowlisted hosts match stm v0.4.0:** `github.com`,
   `raw.githubusercontent.com`, `gitlab.com`, `codeberg.org`. HTTPS only.
   Re-validate every redirect hop. No `--allow-host` on the portal.
6. **Tests never hit the live network** for palette fetches. Inject a Fetch
   stub. GitHub OAuth is stubbed in tests (`POST /v1/auth/dev` is test/dev only).
7. **Submit is the gate.** A hostile palette that fails `stm lint` is not
   inserted. Re-lint of an existing row may set `broken=true`; it must not
   replace `source_url` with cached bytes.

## Commands

```sh
make test          # STM_BIN=pinned stm; go test ./...
make vet
make run           # STM_PORTAL_DEV_AUTH=1
```

CI is macOS so the worker exercises the same userland `stm` is written for.

## Client-repo rules do not apply here

bash 3.2 / BSD userland / one-file `bin/stm` are load-bearing **over there**.
This repo is Go + SQLite. Do not copy those constraints in a way that blocks
a website. Do not weaken them by “helping” from this side (no palette eval,
no serving files as the install source).
