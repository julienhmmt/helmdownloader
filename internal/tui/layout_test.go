package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"charm.land/bubbles/v2/list"
	"charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/julienhmmt/helmdownloader/pkg/artifacthub"
	"github.com/julienhmmt/helmdownloader/pkg/images"
	"github.com/julienhmmt/helmdownloader/pkg/pipeline"
)

func TestScreens_FitTheTerminal(t *testing.T) {
	long := strings.Repeat("registry.example/very/long/path/", 4) + "image:1.0.0"
	for _, size := range []struct{ w, h int }{{40, 14}, {60, 18}, {80, 24}, {200, 60}} {
		for state := stateSearch; state <= stateThemeMenu; state++ {
			t.Run(fmt.Sprintf("%dx%d/state%d", size.w, size.h, state), func(t *testing.T) {
				var m = newTestModel()
				m.width, m.height = size.w, size.h
				m.selectedPkg = artifacthub.Package{Name: "argo-cd", RepoName: "argo"}
				m.selectedVersion = "1.0.0"
				for i := 0; i < 40; i++ {
					m.reviewImages = append(m.reviewImages, images.Image{Ref: long, Selected: true})
					m.failures = append(m.failures, pipeline.ImageFailure{Ref: long, Err: errors.New(strings.Repeat("boom ", 60))})
					m.imageProgress[fmt.Sprintf("%s-%d", long, i)] = imageProgress{written: 1, total: 2}
					m.allPackages = append(m.allPackages, artifacthub.Package{Name: long})
				}
				m.refreshResults()
				m.err = errors.New(strings.Repeat("helm failed: ", 200))
				m.bundlePath = "/var/tmp/" + long + ".tar.gz"
				m.state = state
				m.sizeLists()

				var out = m.render()
				assert.LessOrEqual(t, lipgloss.Width(out), size.w, "too wide")
				// The done screen keeps whole paths, so it may clip instead.
				assert.LessOrEqual(t, lipgloss.Height(out), size.h, "too tall:\n%s", stripANSI(out))
			})
		}
	}
}

func TestDownloadReview_EscReturnsToImages(t *testing.T) {
	var m = newTestModel()
	m.state = stateDownloadReview
	m.reviewImages = []images.Image{{Ref: "nginx:1", Selected: true}}

	got, cmd := m.handleDownloadReviewKey(keyPress("esc"))

	assert.Equal(t, stateReview, got.(model).state)
	assert.Nil(t, cmd)
}

func TestResults_EscClearsAppliedFilterFirst(t *testing.T) {
	var m = newTestModel()
	m.state = stateResults
	m.allPackages = []artifacthub.Package{{Name: "argo-cd"}}
	m.refreshResults()
	m.results.SetFilterText("argo")
	require.Equal(t, list.FilterApplied, m.results.FilterState())

	got, _ := m.handleResultsKey(keyPress("esc"))

	assert.Equal(t, stateResults, got.(model).state)
	assert.Equal(t, list.Unfiltered, got.(model).results.FilterState())
}

func TestVersionsFetch_ErrorAndCancelReturnToResults(t *testing.T) {
	ret, ok := errorReturnState("versions", true)
	assert.True(t, ok)
	assert.Equal(t, stateResults, ret)
}

func TestResetSession_KeepsDetectedBackground(t *testing.T) {
	var m = newTestModel()
	m.detectedIsDark = false
	m.bgKnown = true

	fresh, _ := m.resetSession(false)

	assert.False(t, fresh.bgIsDark)
}

func TestFailureReason_CancelledAndPrefixed(t *testing.T) {
	assert.Equal(t, "cancelled before completion",
		failureReason(pipeline.ImageFailure{Ref: "a:1", Err: fmt.Errorf("get: %w", context.Canceled)}))
	assert.Equal(t, "denied",
		failureReason(pipeline.ImageFailure{Ref: "a:1", Err: errors.New("pull a:1: denied")}))
}
