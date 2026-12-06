package helm

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/julienhmmt/helmdownloader/pkg/log"
)

func TestNew_DefaultsBinary(t *testing.T) {
	assert.Equal(t, "helm", New("", "", log.Discard()).bin)
	assert.Equal(t, "/opt/helm", New("/opt/helm", "", log.Discard()).bin)
}

func TestFindChart_PrefersConventionalName(t *testing.T) {
	dir := t.TempDir()
	want := filepath.Join(dir, "argo-cd-5.0.0.tgz")
	require.NoError(t, os.WriteFile(want, []byte("x"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "other.tgz"), []byte("y"), 0o644))

	got, err := findChart(dir, "argo-cd", "5.0.0")
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func TestFindChart_FallsBackToAnyTgz(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "renamed-chart.tgz")
	require.NoError(t, os.WriteFile(other, []byte("y"), 0o644))

	got, err := findChart(dir, "argo-cd", "5.0.0")
	require.NoError(t, err)
	assert.Equal(t, other, got)
}

func TestFindChart_NoArchiveErrors(t *testing.T) {
	_, err := findChart(t.TempDir(), "argo-cd", "5.0.0")
	assert.ErrorContains(t, err, "no chart archive")
}

func TestTemplateOptions_AppendArgs(t *testing.T) {
	args := []string{"template", "release", "chart.tgz"}
	WithValuesFile("custom.yaml")(&args)
	WithSetValue("monitoring.enabled=true")(&args)
	assert.Equal(t, []string{
		"template", "release", "chart.tgz",
		"--values", "custom.yaml",
		"--set", "monitoring.enabled=true",
	}, args)
}

func TestCheck_MissingBinary(t *testing.T) {
	err := New("helm-binary-that-does-not-exist-xyz", "", log.Discard()).Check(context.Background())
	assert.ErrorContains(t, err, "not found")
}

func TestCheck_PresentButFails(t *testing.T) {
	// "false" exists on PATH but exits non-zero, standing in for a broken helm.
	if _, err := os.Stat("/usr/bin/false"); err != nil {
		t.Skip("/usr/bin/false unavailable")
	}
	err := New("false", "", log.Discard()).Check(context.Background())
	assert.ErrorContains(t, err, "failed to run")
}

func TestCheck_PresentAndRunnable(t *testing.T) {
	// "true" exists and exits zero, standing in for a working helm.
	err := New("true", "", log.Discard()).Check(context.Background())
	assert.NoError(t, err)
}

// writeChartArchive builds a minimal .tgz with the given "tar-path -> content"
// entries, mirroring how helm packages a chart with vendored subcharts.
func writeChartArchive(t *testing.T, files map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "chart-1.0.0.tgz")
	f, err := os.Create(path)
	require.NoError(t, err)
	defer func() { require.NoError(t, f.Close()) }()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for name, content := range files {
		require.NoError(t, tw.WriteHeader(&tar.Header{
			Name: name, Mode: 0o644, Size: int64(len(content)), Typeflag: tar.TypeReg,
		}))
		_, err := tw.Write([]byte(content))
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	return path
}

func TestSubchartValues_ReturnsOnlySubchartFiles(t *testing.T) {
	path := writeChartArchive(t, map[string]string{
		"mychart/values.yaml":                     "parent: true\n",
		"mychart/Chart.yaml":                      "name: mychart\n",
		"mychart/charts/redis/values.yaml":        "redisImage: redis:7\n",
		"mychart/charts/redis/templates/dep.yaml": "kind: Deployment\n",
		"mychart/charts/sub/charts/x/values.yaml": "deepImage: nginx:1.27\n",
	})
	got, err := New("helm", "", log.Discard()).SubchartValues(path)
	require.NoError(t, err)
	require.Len(t, got, 2)
	joined := got[0] + "\n" + got[1]
	assert.Contains(t, joined, "redisImage: redis:7")
	assert.Contains(t, joined, "deepImage: nginx:1.27")
	assert.NotContains(t, joined, "parent: true")
}

func TestSubchartValues_MissingArchiveErrors(t *testing.T) {
	_, err := New("helm", "", log.Discard()).SubchartValues("/no/such/chart.tgz")
	assert.ErrorContains(t, err, "open chart archive")
}

func TestIsolatedHelmEnv_PointsAtPrivateHome(t *testing.T) {
	home := t.TempDir()
	env, err := isolatedHelmEnv(home)
	require.NoError(t, err)

	wantCache := filepath.Join(home, ".helm", "repository")
	wantConfig := filepath.Join(home, ".helm", "repositories.yaml")
	assert.Contains(t, env, "HELM_REPOSITORY_CACHE="+wantCache)
	assert.Contains(t, env, "HELM_REPOSITORY_CONFIG="+wantConfig)

	// The cache directory is created so helm can write the fetched index; the
	// config file is intentionally absent (helm reads a missing file as empty),
	// which is what keeps the user's global repos out of the pull.
	info, err := os.Stat(wantCache)
	require.NoError(t, err)
	assert.True(t, info.IsDir())
	_, err = os.Stat(wantConfig)
	assert.True(t, os.IsNotExist(err), "repositories.yaml must not be created")
}

// fakeHelm writes a script standing in for helm: it creates
// "<--destination>/renamed-1.0.0.tgz" and exits 0.
func fakeHelm(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "helm")
	script := `#!/bin/sh
dest=""
while [ $# -gt 0 ]; do
  if [ "$1" = "--destination" ]; then dest="$2"; fi
  shift
done
echo chart > "$dest/renamed-1.0.0.tgz"
`
	require.NoError(t, os.WriteFile(path, []byte(script), 0o755))
	return path
}

func TestPull_IgnoresStaleArchiveInWorkDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	work := t.TempDir()
	stale := filepath.Join(work, "aaa-stale.tgz")
	require.NoError(t, os.WriteFile(stale, []byte("old"), 0o644))

	res, err := New(fakeHelm(t), "", log.Discard()).Pull(context.Background(), "app", "https://example.invalid", "1.0.0", work, false)
	require.NoError(t, err)
	assert.Equal(t, "renamed-1.0.0.tgz", filepath.Base(res.ChartPath))
	_, err = os.Stat(stale)
	assert.NoError(t, err, "user file in work dir must not be touched")
}

func TestPull_ClearsPreviousPullArchives(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	work := t.TempDir()
	client := New(fakeHelm(t), "", log.Discard())

	first, err := client.Pull(context.Background(), "app", "https://example.invalid", "1.0.0", work, false)
	require.NoError(t, err)
	old := filepath.Join(filepath.Dir(first.ChartPath), "aaa-old.tgz")
	require.NoError(t, os.Rename(first.ChartPath, old))

	second, err := client.Pull(context.Background(), "app", "https://example.invalid", "1.0.0", work, false)
	require.NoError(t, err)
	assert.Equal(t, "renamed-1.0.0.tgz", filepath.Base(second.ChartPath))
	_, err = os.Stat(old)
	assert.True(t, os.IsNotExist(err), "previous pull archive must be removed")
}

func TestSubchartValues_SkipsOversizedFile(t *testing.T) {
	huge := strings.Repeat("a", maxValuesFileSize+1)
	path := writeChartArchive(t, map[string]string{
		"mychart/charts/big/values.yaml":   huge,
		"mychart/charts/small/values.yaml": "smallImage: busybox\n",
	})
	got, err := New("helm", "", log.Discard()).SubchartValues(path)
	require.NoError(t, err)
	require.Len(t, got, 1, "oversized subchart values must be skipped, not truncated")
	assert.Equal(t, "smallImage: busybox\n", got[0])
}

func TestBuildPullArgs_DoubleDashPrecedesPositional(t *testing.T) {
	const chartDir = "/work/chart-pull"
	tests := []struct {
		name  string
		chart string
		repo  string
		oci   bool
		want  []string
	}{
		{
			name: "helm repo chart", chart: "app", repo: "https://charts.example.com", oci: false,
			want: []string{"pull", "--repo", "https://charts.example.com",
				"--version", "1.2.3", "--destination", chartDir, "--", "app"},
		},
		{
			name: "oci chart", chart: "oci://registry.example.com/charts", repo: "oci://registry.example.com/charts/", oci: true,
			want: []string{"pull", "--version", "1.2.3", "--destination", chartDir,
				"--", "oci://registry.example.com/charts"},
		},
		{
			name: "chart name that looks like a flag", chart: "--set", repo: "https://charts.example.com", oci: false,
			want: []string{"pull", "--repo", "https://charts.example.com",
				"--version", "1.2.3", "--destination", chartDir, "--", "--set"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildPullArgs(tt.chart, tt.repo, "1.2.3", chartDir, tt.oci)
			assert.Equal(t, tt.want, got)
		})
	}
}
