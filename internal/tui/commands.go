package tui

import (
	"context"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"github.com/julienhmmt/helmdownloader/pkg/artifacthub"
	"github.com/julienhmmt/helmdownloader/pkg/bundle"
	"github.com/julienhmmt/helmdownloader/pkg/images"
	"github.com/julienhmmt/helmdownloader/pkg/pipeline"
)

// searchCmd queries ArtifactHub for charts matching query. seq tags the
// result so the update loop can drop it if the request was superseded.
func searchCmd(ctx context.Context, client *artifacthub.Client, query string, limit int, seq uint64) tea.Cmd {
	return func() tea.Msg {
		packages, err := client.Search(ctx, query, limit)
		if err != nil {
			return errMsg{seq: seq, err: err}
		}
		return searchResultMsg{seq: seq, packages: packages}
	}
}

// versionsCmd fetches the available versions of the selected package.
func versionsCmd(ctx context.Context, client *artifacthub.Client, pkg artifacthub.Package, seq uint64) tea.Cmd {
	return func() tea.Msg {
		versions, err := client.Versions(ctx, pkg.RepoName, pkg.Name)
		if err != nil {
			return errMsg{seq: seq, err: err}
		}
		return versionsMsg{seq: seq, versions: versions}
	}
}

// prepareCmd pulls and renders the chart, returning its discovered images.
func prepareCmd(ctx context.Context, pl *pipeline.Pipeline, pkg artifacthub.Package, version string, seq uint64) tea.Cmd {
	return func() tea.Msg {
		prepared, err := pl.Prepare(ctx, pkg, version)
		if err != nil {
			return errMsg{seq: seq, err: err}
		}
		return preparedMsg{seq: seq, prepared: prepared}
	}
}

// sendProgress delivers a progress message, blocking until the UI takes it or
// the run is cancelled. Blocking keeps progress lossless; ctx keeps a cancelled
// worker from waiting forever on a UI that has stopped draining the channel.
func sendProgress(ctx context.Context, activity chan<- tea.Msg, msg tea.Msg) {
	select {
	case activity <- msg:
	case <-ctx.Done():
	}
}

// downloadCmd saves the given image refs in a goroutine, streaming per-image
// progress over the model's channel. It returns immediately; progress is
// consumed by waitForActivity, and the pass ends with a downloadDoneMsg.
func downloadCmd(ctx context.Context, pl *pipeline.Pipeline, prepared pipeline.Prepared, refs []string, activity chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		go func() {
			entries, failures, err := pl.Download(ctx, prepared, refs,
				func(current, total int, ref string, perr error) {
					sendProgress(ctx, activity, progressMsg{current: current, total: total, ref: ref, err: perr})
				},
				func(ref string, written, total int64) {
					// Non-blocking: byte updates are advisory, so drop them rather
					// than stall the puller if the UI is busy draining the channel.
					select {
					case activity <- byteProgressMsg{ref: ref, written: written, total: total}:
					default:
					}
				})
			// Always deliver the final message: after a cancel the UI waits
			// for it. If the program is quitting nobody receives, and this
			// goroutine ends with the process.
			if err != nil {
				activity <- errMsg{err: err}
				return
			}
			activity <- downloadDoneMsg{entries: entries, failures: failures}
		}()
		return waitForActivity(activity)()
	}
}

// bundleCmd assembles the downloaded entries into the final archive.
func bundleCmd(pl *pipeline.Pipeline, prepared pipeline.Prepared, pkg artifacthub.Package, version string, entries []bundle.ImageEntry) tea.Cmd {
	return func() tea.Msg {
		path, err := pl.Bundle(prepared, pkg, version, entries)
		if err != nil {
			return errMsg{err: err}
		}
		return doneMsg{bundlePath: path}
	}
}

// waitForActivity blocks on the activity channel and returns the next message.
func waitForActivity(ch chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		return <-ch
	}
}

// cleanupCmd removes the work directory when it is a temporary one created by
// Prepare. A user-configured persistent work dir (cfg.WorkDir) is preserved so
// -resume can reuse its tarballs across runs; pipeline.Bundle already prunes
// the per-bundle artifacts (images/ and the chart archive) from it.
func cleanupCmd(dir string, temp bool) tea.Cmd {
	return func() tea.Msg {
		if dir != "" && temp {
			_ = os.RemoveAll(dir)
		}
		return nil
	}
}

func saveReviewCmd(path string, imgs []images.Image, overwrite bool) tea.Cmd {
	var snapshot = append([]images.Image(nil), imgs...)
	return func() tea.Msg {
		if !overwrite {
			if _, err := os.Lstat(path); err == nil {
				return savedReviewMsg{path: path, overwriteRequired: true}
			} else if !os.IsNotExist(err) {
				return savedReviewMsg{path: path, err: fmt.Errorf("check review path: %w", err)}
			}
		}
		return savedReviewMsg{path: path, err: exportImages(path, snapshot)}
	}
}
