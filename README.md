# stm-portal

Listings of **author palette URLs** for [stm](https://github.com/noomz/sketchybar-theme-manager). The portal does **not** host palette files. `stm install` always fetches the author's `source_url`.

Parent work: [sketchybar-theme-manager#7](https://github.com/noomz/sketchybar-theme-manager/issues/7) (API), [sketchybar-theme-manager#8](https://github.com/noomz/sketchybar-theme-manager/issues/8) (web).

## Trust

A palette is untrusted data. Submit fetches `source_url` and shells out to **pinned `stm lint` (v0.4.0)**. This process does not reimplement the allowlist in Go. A cache of the last lint-ok TOML is preview-only — it is never what `stm install` writes.

## Frozen JSON contract

Do not drift. The client (`stm search` / `install <slug>` / `login` / `publish`) depends on these shapes.

```
GET  /v1/themes?q=       → [{ slug, name, author, source_url, rating, installs }]
GET  /v1/themes/<slug>   → { slug, name, source_url, ref, sha256, broken }
POST /v1/themes          → { source_url }           (GitHub OAuth)
POST /v1/stats/install   → { slug }                 (after successful local install)
```

Every `source_url` in a response is the **author's** URL.

Allowlisted fetch hosts (same as stm v0.4.0): `github.com`, `raw.githubusercontent.com`, `gitlab.com`, `codeberg.org`. HTTPS only. Redirect hops are re-checked against the allowlist.

Extra endpoints (not a client contract): `GET /v1/themes/<slug>/preview` (swatches), `POST /v1/themes/<slug>/vote` `{ value: 1–5 }`.

## Website

Server-rendered catalog. Swatches come from stored listing data — the browser does not fetch the author’s TOML.

| Page | |
| --- | --- |
| `GET /?q=` | Index / search (same `q` as the JSON list) |
| `GET /themes/<slug>` | Swatch strip, rating, install count, copy `stm install <slug>` |
| `GET /submit` | Form → same lint-on-submit as `POST /v1/themes` |
| `GET /login` | GitHub OAuth (`/dev/login` when `STM_PORTAL_DEV_AUTH=1`) |

Copying `stm install <slug>` is **not** an install and does not increment the counter. Counts only move via `POST /v1/stats/install` after a successful local slug install. Broken listings stay visible with a banner; they are not installable via slug.

## Run

Local (sibling `bin/stm` if that checkout is v0.4.0):

```sh
make run
```

Production (Docker Compose, loopback only — nginx terminates TLS):

```sh
docker compose up -d --build
# listens on 127.0.0.1:8077
```

Do not add this stack to another compose project on the host.

Dev auth (local only — never in production):

```sh
curl -s -X POST localhost:8080/v1/auth/dev \
  -d '{"login":"alice"}'
# → {"token":"…","login":"alice"}

curl -s -X POST localhost:8080/v1/themes \
  -H "Authorization: Bearer $TOKEN" \
  -d '{"source_url":"https://raw.githubusercontent.com/alice/themes/main/nord.toml"}'
```

Environment:

| Variable | Default | Notes |
| --- | --- | --- |
| `STM_BIN` | required | Path to pinned `stm` |
| `STM_PIN_VERSION` | `0.4.0` | `stm version` must match |
| `STM_PORTAL_LISTEN` | `127.0.0.1:8080` | |
| `STM_PORTAL_DB` | `./data/portal.db` | SQLite |
| `STM_PORTAL_STALE` | `24h` | Re-lint on GET when older |
| `STM_PORTAL_DEV_AUTH` | unset | `1` enables `POST /v1/auth/dev` |
| `STM_PORTAL_GITHUB_CLIENT_ID` | | GitHub OAuth app |
| `STM_PORTAL_GITHUB_CLIENT_SECRET` | | |
| `STM_PORTAL_GITHUB_REDIRECT_URL` | | e.g. `http://127.0.0.1:8080/v1/auth/github/callback` |

Pin stm without a sibling checkout:

```sh
make pin    # scripts/fetch-stm.sh → .vendor/stm @ v0.4.0
```

## Client

Shipped in [sketchybar-theme-manager](https://github.com/noomz/sketchybar-theme-manager) (#9 / #10):

```sh
stm search [query]
stm install <slug>
stm login
stm publish <spec>
stm logout
```

The worker stays pinned at **stm lint v0.4.0**, even if the client on `main` is newer.
