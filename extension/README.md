# models.dev Matcher — OpenChamber extension

OpenChamber panel (rail icon + full-screen page) that matches the models in
`~/.config/opencode/opencode.json(c)` against the models.dev catalog and
writes the chosen capabilities back — same matching rules as the Go tool in
this repo (`internal/modelsdev`, `internal/mapper`), ported to TypeScript.
**The Go application is unchanged and remains fully usable standalone** for
other scenarios (CLI `--validate` / `--match-report` / `--self-test`, direct
web UI). Keep the Go and TS implementations in sync when matching rules change.

## How it works

- Panel reads/writes the global OpenCode config via the host
  (`filesystem` capability, atomic host writes) — no server, port, or domain.
- Catalog is fetched from `https://models.dev/api.json` (declared `origins`;
  the endpoint sends `access-control-allow-origin: *`).
- Saves are surgical (jsonc-parser): only the one model entry is replaced,
  comments/formatting/other providers stay byte-identical. A timestamped
  `.bak` is written first, and a save is refused if the file changed on disk
  since it was loaded (fingerprint check `configText` equality).
- OpenCode watches the config file and reloads live; no restart needed.

## Develop / install locally

```bash
cd extension
npm install
npm run build   # esbuild -> panel/main.js (single IIFE file, as required)
npm test        # pure-logic tests (catalog/mapper/config), no host needed
```

Then in OpenChamber: **Settings → Extensions**, paste this folder's absolute
path (`…/modesdev-matcher/extension`), Add, and approve the filesystem +
`https://models.dev` origin permissions. The icon appears on the panel rail;
**Extension pages** opens the wide two-column layout.

A folder install runs straight from the folder — edit, `npm run build`,
reload. For distribution, ship the built `panel/main.js` in a zip/git repo
(git installs can update in place; zip/folder copies cannot auto-update).

## Permissions declared

- `filesystem`: `~/.config/opencode/opencode.json(c)` and timestamped
  `.bak` siblings (read/write).
- `origins`: `https://models.dev` (read-only catalog fetch).

No OpenCode plugin, no local service, no network beyond models.dev.

## Layout

```
panel/main.ts          host wiring + UI (vanilla DOM, host theme tokens)
panel/core/catalog.ts  models.dev parse/search/auto-match (Go port)
panel/core/mapper.ts   EditState read/import/apply (Go port)
panel/core/config.ts   model listing + surgical jsonc-parser writes
panel/index.html, styles.css, main.js (built)
test/core.test.ts      node:test over the pure core modules
```

## Known v1 limits

- Config must parse as JSONC; files over the host's 2 MB read limit are out
  of scope (typical configs are a few KB).
- Catalog is fetched fresh on open (no on-disk 12h cache like the Go tool);
  repeated opens re-download ~7 MB. A service-based cache is a possible v2.
- No project-local `.opencode/opencode.json` support — global config only,
  matching the Go tool's default path.
