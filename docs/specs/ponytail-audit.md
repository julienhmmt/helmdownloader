# Ponytail audit fixes — spec and tasks

Source: ponytail audit of 2026-12-06. Each task = one workstream (disjoint files, so they can run in parallel).
Rules: AGENTS.md hard rules. Wrap errors with `%w`. Test first where logic changes. Small diffs. No new deps.

## W1 — images (`pkg/images/`)
- **F1 Retag digest collision.** `Retag` with no tag but a digest must use tag `strings.ReplaceAll(digest, ":", "-")` (e.g. `sha256-<hex>`), not `latest`. Update the test that asserts `:latest`; add a test: two digests → two different DestRefs.
- **F3 Silent image loss.** In `collectImages` add a `map[any]any` case that recurses and matches key `fmt.Sprint(k)` equal (EqualFold) to `image`. On a YAML decode error in the doc loop, do not stop silently: skip that doc, continue if the decoder can, and report the skipped count (return value or logger — pick the smallest API change; keep `Extract` callers compiling). Tests for both cases (`{80: http, image: nginx:1.27}`; syntax error in doc 2, valid doc 3).

## W2 — pipeline and bundle (`pkg/pipeline/`, `pkg/bundle/`)
- **F2 Sidecar injection.** `reusableTarball` accepts the `.digest` only if it matches `^sha256:[0-9a-f]{64}$`, else re-pull. `buildLoadScript` skips any digest not matching. Tests: digest with newline+command is rejected and never appears in load.sh.
- **F4 Verify.** `bundle.Verify`: error on a duplicate tar entry name; error on any archive file not listed in `sha256sums.txt` (except `sha256sums.txt` itself). Tests for both.
- **F7 Lock.** `pipeline.go` ~247-265: call `writeResumeSidecars` after `mu.Unlock()`, only when `err == nil`.
- **F14 No retry on permanent errors.** `saveWithRetry`: no retry when `errors.As(err, *transport.Error)` has status 401/403/404. Test with a fake saver.
- **F17 (part) Duplicates.** Merge `unsafeChars` (pipeline) and `unsafeNameChars` (bundle) into one; merge `fileSHA256` with the bundle hashing helper. Keep the package layout simple (export from bundle, or small shared file). No behaviour change.
- **F18 (part)** `download_test.go:138-150`: replace sleep/peak assertion with a channel barrier (two saves in flight, with timeout).

## W3 — main and config (`main.go`, `pkg/config/`)
- **F5** `-log-file` flag default `""`; apply when non-empty (CLI wins); fall back to `helmdownloader.log` only if both empty. Update README flag text if it says otherwise. Test if main logic is testable, else test a small extracted helper.
- **F6** In `config.Load`, expand a leading `~/` (or bare `~`) via `os.UserHomeDir` for OutputDir, WorkDir, TempDir, LogFile, ExportImages, ImportImages. Test with `t.Setenv("HOME", ...)`.
- **F17 (part)** delete the redundant `go func(){ <-ctx.Done(); stop() }()` in `main.go` (~263-266) if `NotifyContext` already covers it.
- **F18 (part)** `config_test.go:64,215`: replace silent `t.Skip` with a failure unless env `CI` is unset.

## W4 — helm, registry, artifacthub (`pkg/helm/`, `pkg/registry/`, `pkg/artifacthub/`)
- **F15** values.yaml read: read `maxValuesFileSize+1`; if longer, log warning and skip the file. Test.
- **F16** `helm.Pull` non-OCI branch: add `"--"` before positional args. Test the built args (existing seam).
- **F17 (part)** remove unused `PullResult.Dir` (grep first); dedupe the proxied transport clone between `registry.go` and `artifacthub/client.go` only if it is a clear small win, else leave and say why.

## W5 — TUI (`internal/tui/`)
- **F8** `update.go` `preparedMsg` drop branch: if `TempWorkDir` is set, return the existing cleanup cmd. Test that the dir is removed.
- **F9** Add a request sequence number to `searchResultMsg`, `versionsMsg`, `preparedMsg`, `errMsg`; drop messages that do not match the current request. Bump the number when a request starts or is cancelled. Test: stale message ignored.
- **F10** `commands.go:57-63`: send `progressMsg` with `select { case activity <- msg: case <-ctx.Done(): }`. Keep byte progress non-blocking.
- **F18 (part)** `TestViewRendersEveryScreen`: assert real content per state (a distinguishing string), not just `NotEmpty`. Add a `WindowSizeMsg` table test (0x0, 1x1, 10x3, 20x5).

## W6 — CI and build (`.github/`, `Makefile`)
- **F11** `go.yml` test step and `make test-race` / `make test`: add `-short`. Add `make smoke`: `go test -run Smoke -count=1 ./pkg/pipeline/`. Mention in AGENTS.md/README only if they list make targets.
- **F12** Pin every `uses:` in all workflows to a full commit SHA with a `# vX` comment (resolve SHAs with `gh api repos/<owner>/<repo>/git/ref/tags/<tag>`; for annotated tags dereference). `release.yml`: `persist-credentials: false` on checkout.
- **F13** Remove `id-token: write` from `plumber.yml` (and its stale comment).

## Done when
`make test-race` green; `gofmt`/`goimports` clean; `go vet ./...` clean; one commit per workstream; no behaviour change beyond the listed fixes.
