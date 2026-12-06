package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/julienhmmt/helmdownloader/pkg/artifacthub"
	"github.com/julienhmmt/helmdownloader/pkg/pipeline"
)

// A search that was cancelled and then superseded must not overwrite the
// results of the newer search: its message carries an older request seq.
func TestSearchResultMsg_StaleSeqIgnored(t *testing.T) {
	m := newTestModel()
	m.state = stateSearching
	m.reqSeq = 2
	got, _ := m.Update(searchResultMsg{seq: 1, packages: []artifacthub.Package{{Name: "old"}}})
	m2 := got.(model)
	assert.Equal(t, stateSearching, m2.state)
	assert.Empty(t, m2.allPackages)
}

func TestVersionsMsg_StaleSeqIgnored(t *testing.T) {
	m := newTestModel()
	m.state = stateSearching
	m.reqSeq = 2
	got, _ := m.Update(versionsMsg{seq: 1, versions: []artifacthub.Version{{Version: "1.0.0"}}})
	m2 := got.(model)
	assert.Equal(t, stateSearching, m2.state)
}

func TestErrMsg_StaleSeqIgnored(t *testing.T) {
	m := newTestModel()
	m.state = stateSearching
	m.reqSeq = 2
	got, _ := m.Update(errMsg{seq: 1, err: errors.New("boom")})
	m2 := got.(model)
	assert.Equal(t, stateSearching, m2.state)
	assert.NoError(t, m2.err)
}

// Esc on a busy search bumps the request seq so the in-flight result is stale.
func TestHandleBusyKey_EscBumpsRequestSeq(t *testing.T) {
	m := newTestModel()
	m.state = stateSearching
	m.reqSeq = 4
	got, _ := m.handleBusyKey(keyPress("esc"))
	assert.Equal(t, uint64(5), got.(model).reqSeq)
}

// A prepare that finishes after its request was superseded must not enter
// review, and the temp work dir it created must be removed.
func TestPreparedMsg_StaleSeqRemovesTempDir(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "chart.tgz"), []byte("x"), 0o644))
	m := newTestModel()
	m.state = statePreparing
	m.reqSeq = 2
	stale := preparedMsg{seq: 1, prepared: pipeline.Prepared{WorkDir: dir, TempWorkDir: true}}

	got, cmd := m.Update(stale)
	m2 := got.(model)
	assert.Equal(t, statePreparing, m2.state)
	assert.Empty(t, m2.prepared.WorkDir)
	require.NotNil(t, cmd)
	_ = cmd()

	_, err := os.Stat(dir)
	assert.True(t, os.IsNotExist(err), "stale prepare temp dir should be removed")
}

// sendProgress must not block forever once the run is cancelled, even when
// nobody is draining the activity channel.
func TestSendProgress_CancelledDoesNotBlock(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	activity := make(chan tea.Msg) // unbuffered, no reader
	done := make(chan struct{})
	go func() {
		sendProgress(ctx, activity, progressMsg{current: 1, total: 2})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("sendProgress blocked after cancel")
	}
}

func TestSendProgress_DeliversWhenReaderReady(t *testing.T) {
	activity := make(chan tea.Msg)
	go sendProgress(context.Background(), activity, progressMsg{current: 1, total: 2})
	select {
	case msg := <-activity:
		assert.Equal(t, progressMsg{current: 1, total: 2}, msg)
	case <-time.After(2 * time.Second):
		t.Fatal("progress message was not delivered")
	}
}
