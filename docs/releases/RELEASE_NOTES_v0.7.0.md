# HelmDownloader v0.7.0

Bundles are now compressed with zstd by default. Image discovery and bundle safety are fixed, input from charts, registries and ArtifactHub is sanitized, `batch` takes the same flags as the TUI, and the TUI has a new layout.

## Before you upgrade

- **The default bundle is now `.tar.zst`, not `.tar.gz`.** The airgapped machine needs `tar` with zstd support (`tar --zstd -xf <bundle>.tar.zst`). To keep gzip, use `-compression gzip` or set `compression: "gzip"` in the config file.
- Scripts that expect a `*.tar.gz` file name must be updated, or must set gzip.

## Changes

- **zstd by default** — gzip stays available
- **`batch` flags** — `batch` accepts the same flags as the TUI, except `-theme`, `-export-images` and `-import-images`. With `log_level: debug` and no `log_file`, it now writes `helmdownloader.log`
- **TUI** — one layout on every screen, with a header showing the steps, and lists that adapt to small terminals
- **Faster gzip** — about 1.47x faster than before on incompressible data (128 MiB, 4 cores), same ratio
- **Less disk I/O** — image tarballs are no longer re-read to hash them when the work directory is temporary

## Fixes

- **Registry with a port** — with a registry prefix, an image from `host:5000/...` no longer fails; the port is written `host-5000` in the destination
- **TUI navigation** — `esc` clears an applied filter first, `q` no longer quits without cleanup, filters are reset on a new search, and the failed-images screen scrolls and returns to Review
- **Broken YAML document** — a syntax error in one rendered document no longer drops the images of the following ones. The bundle is marked `partial`, `manifest.json` lists `skippedDocuments`, and `batch` exits non-zero
- **Untagged values images** — an untagged image found only in `values.yaml` is dropped when the rendered chart already pins the same repository, so no extra `latest` is pulled
- **Terminal escape injection** — control sequences from ArtifactHub metadata, image references, helm or registry errors and `manifest.json` are neutralized
- **`verify`** — now rejects entries outside the extraction directory (`../`, absolute paths) and non-canonical paths

## CI and dependencies

- A `Smoke` workflow runs the network and `helm` tests on `main`, daily and on pull requests
- Dependabot also tracks GitHub Actions
- Bubble Tea 2.3.0, klauspost/compress 1.21.0, golang.org/x/sys 0.51.0

## Install

```bash
# Go
go install github.com/julienhmmt/helmdownloader@v0.7.0

# Or download the release asset for your OS/arch from GitHub Releases,
# verify checksums.txt, then run:
./helmdownloader version
```

## Full changelog

https://github.com/julienhmmt/helmdownloader/compare/v0.6.1...v0.7.0
