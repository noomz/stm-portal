# Contributing

This API is the install/publish gate for remote palettes. A bug here lists a
hostile theme or points `stm install` at the wrong bytes.

- Keep the frozen `/v1` JSON field sets unchanged (see README).
- Shell out to pinned `stm lint` (v0.4.0). Do not port the allowlist to Go.
- Tests stub palette fetches. Do not add a test that GETs GitHub.
- Mention [sketchybar-theme-manager#7](https://github.com/noomz/sketchybar-theme-manager/issues/7)
  (or the follow-up issue) in commits/PRs.

```sh
make test
make vet
```
