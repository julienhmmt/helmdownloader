# HelmDownloader v0.6.1

Hardening release from a full code audit: correct image tags for digest-pinned images, safer resume and verify, a more reliable TUI, and pinned CI actions. Same bundle layout as v0.6.0.

## Fixes

- **Digest-pinned images** — images referenced only by digest (`repo@sha256:...`) used to all be retagged `:latest`, so two different digests of one repo overwrote each other when `load.sh` pushed them. They now get a unique `sha256-<hex>` tag
- **Image discovery** — images under a map with a non-string key (for example `{80: http, image: nginx:1.27}`) are now found. A rendered YAML document that cannot be parsed is counted and logged as a warning instead of being skipped silently. Documents after a syntax error are still not scanned (parser limit)
- **Resume safety** — a `.digest` sidecar must be `sha256:<64 hex>`; anything else is re-pulled and never written into `load.sh`
- **`verify`** — now rejects duplicate archive entries, files not listed in `sha256sums.txt`, and symlinks or other non-regular entries
- **Retries** — registry errors 401, 403 and 404 are no longer retried, so a missing or private image fails at once
- **Resume performance** — sidecar hashing no longer runs under the global download lock, so large images do not stall other workers
- **`-log-file`** — the flag now overrides `log_file` from the config file
- **Config paths** — a leading `~` is expanded in `output_dir`, `work_dir`, `temp_dir`, `log_file`, `export_images` and `import_images`. Quote it in YAML (`"~/bundles"`), because an unquoted `~` is YAML null
- **Helm** — the chart name is passed after `--`, so a name starting with `-` is not read as a flag. A subchart `values.yaml` over 8 MiB is skipped with a warning instead of being cut in half
- **TUI** — late results from a cancelled search, version lookup or prepare are ignored, so they cannot show the wrong chart. A prepare that finishes after Esc now removes its temp directory. Download completions are no longer dropped when the UI is busy

## CI and build

- All GitHub Actions are pinned to full commit SHAs, and the release job no longer keeps the git token in the checkout
- CI and `make test` / `make test-race` run with `-short`. Network and `helm` smoke tests moved to a new `make smoke` target

## Upgrade notes

- Bundles built with digest-only images get new destination tags (`sha256-<hex>` instead of `latest`). Re-run `load.sh` from a new bundle, and update any manifest that pointed at the old `:latest` tag.
- `verify` is stricter: a bundle that was edited after creation will now fail.

## Install

```bash
# Go
go install github.com/julienhmmt/helmdownloader@v0.6.1

# Or download the release asset for your OS/arch from GitHub Releases,
# verify checksums.txt, then run:
./helmdownloader version
```

## Full changelog

https://github.com/julienhmmt/helmdownloader/compare/v0.6.0...v0.6.1
