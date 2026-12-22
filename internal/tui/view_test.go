package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/julienhmmt/helmdownloader/pkg/artifacthub"
	"github.com/julienhmmt/helmdownloader/pkg/bundle"
	"github.com/julienhmmt/helmdownloader/pkg/config"
	"github.com/julienhmmt/helmdownloader/pkg/images"
	"github.com/julienhmmt/helmdownloader/pkg/log"
	"github.com/julienhmmt/helmdownloader/pkg/pipeline"
)

// newTestModel returns a model sized to a known terminal so framed views
// render deterministically.
func newTestModel() model {
	m := newModel(config.Default(), log.Discard())
	m.width, m.height = 100, 40
	return m
}

func TestViewRendersEveryScreen(t *testing.T) {
	base := newTestModel()
	base.selectedPkg = artifacthub.Package{Name: "argo-cd"}
	base.selectedVersion = "5.51.6"
	base.reviewImages = []images.Image{
		{Ref: "quay.io/argoproj/argocd:v2.9.3", Selected: true},
		{Ref: "ghcr.io/dexidp/dex:v2.37.0", Selected: false},
	}
	base.entries = nil
	base.failures = []pipeline.ImageFailure{{Ref: "redis:7.0", Err: errors.New("not found")}}
	base.bundlePath = "archives/argo-cd-5.51.6.tar.gz"
	base.err = errors.New("boom")

	// Each state must render a string unique to that screen, not just non-empty.
	want := map[state]string{
		stateSearch:         "Search ArtifactHub for a Helm chart:",
		stateSearching:      "Searching ArtifactHub",
		statePreparing:      "Pulling and rendering argo-cd 5.51.6",
		stateResults:        "sort: stars",
		stateFilterInput:    "Filter by",
		stateVersions:       "enter select · / filter",
		stateReview:         "Images · argo-cd 5.51.6",
		stateAddImage:       "Add an image reference",
		stateDownloading:    "Downloading images · argo-cd 5.51.6",
		stateDownloadReview: "image(s) failed to download",
		stateBundling:       "Assembling bundle",
		stateDone:           "archives/argo-cd-5.51.6.tar.gz",
		stateError:          "boom",
		stateThemeMenu:      "Theme",
	}
	for s, marker := range want {
		m := base
		m.state = s
		out := stripANSI(m.render())
		assert.Contains(t, out, marker, "state %d missing its screen marker", s)
	}
}

func TestWindowSizeMsg_TinyTerminalsDoNotPanic(t *testing.T) {
	sizes := []struct{ w, h int }{{0, 0}, {1, 1}, {10, 3}, {20, 5}}
	for _, sz := range sizes {
		t.Run(fmt.Sprintf("%dx%d", sz.w, sz.h), func(t *testing.T) {
			m := newTestModel()
			m.state = stateVersions
			m.versions.SetItems(versionsToItems([]artifacthub.Version{{Version: "1.0.0"}}))
			var got tea.Model
			require.NotPanics(t, func() {
				got, _ = m.Update(tea.WindowSizeMsg{Width: sz.w, Height: sz.h})
				_ = got.(model).render()
			})
			assert.Equal(t, sz.w, got.(model).width)
			assert.Equal(t, sz.h, got.(model).height)
		})
	}
}

func TestViewReviewShowsSelectionAndCursor(t *testing.T) {
	m := newTestModel()
	m.state = stateReview
	m.selectedPkg = artifacthub.Package{Name: "argo-cd"}
	m.selectedVersion = "5.51.6"
	m.reviewImages = []images.Image{
		{Ref: "quay.io/argoproj/argocd:v2.9.3", Selected: true},
	}

	out := m.render()
	assert.Contains(t, out, "argo-cd")
	assert.Contains(t, out, "1 selected of 1")
	assert.Contains(t, out, "quay.io/argoproj/argocd:v2.9.3")
}

func TestViewReview_HoverSpansFullRow(t *testing.T) {
	m := newTestModel()
	m.state = stateReview
	m.width, m.height = 100, 40
	m.selectedPkg = artifacthub.Package{Name: "argo-cd"}
	m.selectedVersion = "5.51.6"
	m.reviewImages = []images.Image{
		{Ref: "nginx:1.27", Selected: true},
		{Ref: "redis:7", Selected: false},
	}
	m.reviewCursor = 0
	out := m.render()
	// Full-width hover is applied via lipgloss Width; the row must contain the
	// focused ref and render wider than the bare text alone.
	assert.Contains(t, out, "nginx:1.27")
	assert.Equal(t, m.reviewRowWidth(), m.reviewFrameInnerWidth())
	assert.Greater(t, m.reviewRowWidth(), len("▸ [x] nginx:1.27"))
}

func TestHoverDelegate_SelectedTitleUsesListWidth(t *testing.T) {
	p := resolvePalette(config.ThemeDark, true)
	items := packagesToItems([]artifacthub.Package{
		{Name: "short", Description: "d", Stars: 1},
	}, p)
	l := list.New(items, newHoverDelegate(p), 80, 20)
	l.Title = "Charts"
	l.SetShowHelp(false)
	// Rendering must succeed and the selected row background is width-bound
	// inside the delegate (Width(m.Width())). Smoke-check View is non-empty.
	assert.NotEmpty(t, strings.TrimSpace(l.View()))
}

func TestViewResultsShowsSortFilterStatus(t *testing.T) {
	m := newTestModel()
	m.state = stateResults
	m.allPackages = []artifacthub.Package{
		{Name: "argo-cd", Stars: 200, Author: "jdoe", Organization: "argoproj"},
		{Name: "redis", Stars: 50, Author: "bitnami", Organization: "bitnami"},
	}
	m.sortField = sortStars
	m.sortDir = sortDesc
	m.filterField = filterAuthor
	m.filterValue = "bit"
	m.results.SetItems(packagesToItems(m.visiblePackages(), m.styles.palette))

	out := m.render()
	assert.Contains(t, out, "sort: stars↓")
	assert.Contains(t, out, "filter: author=\"bit\"")
	// The count number is accent-styled, so it's split by ANSI codes from
	// "shown" — check both parts independently.
	assert.Contains(t, out, "shown")
	assert.Contains(t, out, "sort:")
}

func TestViewResultsShowsFilterOff(t *testing.T) {
	m := newTestModel()
	m.state = stateResults
	m.allPackages = []artifacthub.Package{{Name: "argo-cd", Stars: 200}}
	m.sortField = sortName
	m.sortDir = sortAsc
	m.filterField = filterNone
	m.results.SetItems(packagesToItems(m.visiblePackages(), m.styles.palette))

	out := m.render()
	assert.Contains(t, out, "sort: name↑")
	assert.Contains(t, out, "filter: off")
}

func TestViewFilterInputShowsPrompt(t *testing.T) {
	m := newTestModel()
	m.state = stateFilterInput
	m.filterField = filterCompany
	out := m.render()
	assert.Contains(t, out, "Filter by company")
	// "tab" and "cycle" are styled separately by renderHelp, so check
	// each token independently rather than as a contiguous substring.
	assert.Contains(t, out, "tab")
	assert.Contains(t, out, "cycle")
}

func TestRenderHelp_HighlightsKeys(t *testing.T) {
	m := newTestModel()
	out := m.renderHelp("enter select · q quit")
	// Keys are rendered in the accent (selected) style, labels in secondary.
	// Both tokens must be present; the "·" separator must also be present.
	assert.Contains(t, out, "enter")
	assert.Contains(t, out, "select")
	assert.Contains(t, out, "q")
	assert.Contains(t, out, "quit")
	assert.Contains(t, out, "·")
}

func TestRenderHelp_SingleToken(t *testing.T) {
	m := newTestModel()
	out := m.renderHelp("q")
	assert.Contains(t, out, "q")
}

func TestFrameCentersWhenSized(t *testing.T) {
	m := newTestModel()
	out := m.frame("hello")
	// A rounded border draws corner glyphs around the content.
	assert.Contains(t, out, "╭")
	assert.Contains(t, out, "╰")
	assert.Contains(t, out, "hello")
}

func TestHumanBytes(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{1024, "1.0 KiB"},
		{1536, "1.5 KiB"},
		{1024 * 1024, "1.0 MiB"},
		{5 * 1024 * 1024 * 1024, "5.0 GiB"},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, humanBytes(c.in), "humanBytes(%d)", c.in)
	}
}

// stripANSI removes SGR escape sequences so a styled bar can be compared by
// its visible glyphs. The bar fills with "━" and leaves a "─" track.
func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b {
			for i < len(s) && s[i] != 'm' {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func TestMiniBar_Determinate(t *testing.T) {
	m := newModel(config.Default(), log.Discard())
	bar := stripANSI(m.miniBar(5, 10, 10))
	assert.Equal(t, "[━━━━━─────]", bar)
}

func TestMiniBar_Full(t *testing.T) {
	m := newModel(config.Default(), log.Discard())
	bar := stripANSI(m.miniBar(10, 10, 10))
	assert.Equal(t, "[━━━━━━━━━━]", bar)
}

func TestMiniBar_OverFillClamps(t *testing.T) {
	m := newModel(config.Default(), log.Discard())
	bar := stripANSI(m.miniBar(20, 10, 10))
	assert.Equal(t, "[━━━━━━━━━━]", bar)
}

func TestMiniBar_Indeterminate(t *testing.T) {
	m := newModel(config.Default(), log.Discard())
	// 1 cell per MiB; 5 MiB written -> 5 cells of a 10-cell bar.
	bar := stripANSI(m.miniBar(5*1024*1024, 0, 10))
	assert.Equal(t, "[━━━━━─────]", bar)
}

func TestByteLabel_WithTotal(t *testing.T) {
	m := newModel(config.Default(), log.Discard())
	label := m.byteLabel(1024, 2048)
	assert.Contains(t, label, "1.0 KiB")
	assert.Contains(t, label, "2.0 KiB")
}

func TestByteLabel_WithoutTotal(t *testing.T) {
	m := newModel(config.Default(), log.Discard())
	label := m.byteLabel(1024, 0)
	assert.Contains(t, label, "1.0 KiB")
}

func TestViewDone_ShowsVerifyAndImageCount(t *testing.T) {
	m := newTestModel()
	m.state = stateDone
	m.bundlePath = "archives/argo-cd-1.0.0-bundle.tar.gz"
	m.entries = make([]bundle.ImageEntry, 3)
	out := m.render()
	assert.Contains(t, out, "verify")
	assert.Contains(t, out, "3 images")
	assert.Contains(t, out, "load.sh")
	assert.Contains(t, out, "tar xzf archives/argo-cd-1.0.0-bundle.tar.gz")
}

func TestViewDone_ListsSessionPaths(t *testing.T) {
	var m = newTestModel()
	defer m.cancel()
	m.state = stateDone
	m.bundlePath = "b.tar.gz"
	m.sessionBundles = []sessionBundle{{path: "a.tar.gz", included: 1, missing: 2}, {path: "b.tar.gz", included: 3}}
	var output = m.render()
	assert.Contains(t, output, "Session bundles (2):")
	assert.Contains(t, output, "a.tar.gz")
	assert.Contains(t, output, "b.tar.gz")
	assert.Contains(t, output, "add another chart")
	assert.Contains(t, output, "new session")
}

func TestViewDone_ChartOnlyZstdExtractHint(t *testing.T) {
	m := newTestModel()
	m.state = stateDone
	m.bundlePath = "archives/crd-1.0.0-bundle.tar.zst"
	m.entries = nil
	m.failures = nil
	out := m.render()
	assert.Contains(t, out, "chart only")
	assert.Contains(t, out, "tar --zstd -xf archives/crd-1.0.0-bundle.tar.zst")
	assert.NotContains(t, out, "load.sh")
}

func TestBundleExtractCmd(t *testing.T) {
	assert.Equal(t, "tar xzf a.tar.gz", bundleExtractCmd("a.tar.gz"))
	assert.Equal(t, "tar --zstd -xf a.tar.zst", bundleExtractCmd("a.tar.zst"))
	// Bare .zst (not our bundle suffix) must not pick the zstd codec.
	assert.Equal(t, "tar xzf foo.zst", bundleExtractCmd("foo.zst"))
}

func TestViewReview_EmptyListCopy(t *testing.T) {
	m := newTestModel()
	m.state = stateReview
	m.selectedPkg = artifacthub.Package{Name: "crd"}
	m.selectedVersion = "1.0.0"
	m.reviewImages = nil
	out := m.render()
	assert.Contains(t, out, "No images in the review list")
	assert.Contains(t, out, "bundle chart (no images)")
}

func TestViewError_ShowsStepLabel(t *testing.T) {
	m := newTestModel()
	m.state = stateError
	m.errStep = "prepare"
	m.err = errors.New("helm pull failed")
	out := m.render()
	assert.Contains(t, out, "prepare")
	assert.Contains(t, out, "helm pull failed")
}

func TestViewReview_FlagsUnpinnedTag(t *testing.T) {
	m := newTestModel()
	m.state = stateReview
	m.selectedPkg = artifacthub.Package{Name: "web"}
	m.selectedVersion = "1.0.0"
	m.reviewImages = []images.Image{
		{Ref: "nginx:latest", Selected: true},
		{Ref: "redis:7", Selected: true},
	}
	out := m.render()
	assert.Contains(t, out, "⚠ latest")
	// Only the unpinned row is flagged: the marker sits next to nginx, and a
	// pinned tag like redis:7 gets no flag of its own.
	assert.Equal(t, 1, strings.Count(out, "⚠ latest"))
}

func TestViewDownloading_ShowsEscCancel(t *testing.T) {
	m := newTestModel()
	m.state = stateDownloading
	out := m.render()
	assert.Contains(t, out, "esc")
	assert.Contains(t, out, "cancel")
}

func TestViewDownloading_ShowsChartContext(t *testing.T) {
	m := newTestModel()
	m.state = stateDownloading
	m.selectedPkg = artifacthub.Package{Name: "argo-cd"}
	m.selectedVersion = "5.51.6"
	out := m.render()
	assert.Contains(t, out, "argo-cd")
	assert.Contains(t, out, "5.51.6")
}

func TestView_WarnsAboutUnreadableDocuments(t *testing.T) {
	const warning = "1 unreadable YAML document(s): images may be missing"
	for _, screen := range []state{stateReview, stateDone} {
		m := newTestModel()
		m.state = screen
		m.bundlePath = "a.tar.gz"
		assert.NotContains(t, m.render(), warning)
		m.prepared.SkippedDocuments = []string{"app/templates/x.yaml: yaml: bad"}
		assert.Contains(t, m.render(), warning)
		m.cancel()
	}
}

func TestDoneMsg_RecordsUnreadableDocuments(t *testing.T) {
	m := newTestModel()
	defer m.cancel()
	m.state = stateBundling
	m.prepared.SkippedDocuments = []string{"app/templates/x.yaml: yaml: bad"}
	got, _ := m.Update(doneMsg{bundlePath: "a.tar.gz"})
	assert.Equal(t, []sessionBundle{{path: "a.tar.gz", skipped: 1}}, got.(model).sessionBundles)
}
