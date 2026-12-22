package images_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/julienhmmt/helmdownloader/pkg/images"
)

func TestExtract_FindsImagesAndDeduplicates(t *testing.T) {
	manifests := `
apiVersion: apps/v1
kind: Deployment
spec:
  template:
    spec:
      initContainers:
        - name: init
          image: busybox:1.31.1
      containers:
        - name: app
          image: quay.io/argoproj/argocd:v3.2.6
        - name: app-dup
          image: quay.io/argoproj/argocd:v3.2.6
---
apiVersion: v1
kind: Pod
spec:
  containers:
    - image: docker.io/redis:8.2.2-alpine
`
	got := images.Extract(manifests)
	refs := make([]string, 0, len(got))
	for _, img := range got {
		assert.True(t, img.Selected)
		refs = append(refs, img.Ref)
	}
	assert.Equal(t, []string{
		"busybox:1.31.1",
		"docker.io/redis:8.2.2-alpine",
		"quay.io/argoproj/argocd:v3.2.6",
	}, refs)
}

func TestExtract_IgnoresNonImageValues(t *testing.T) {
	manifests := `
kind: Deployment
spec:
  image: ""
  imagePullPolicy: IfNotPresent
  containers:
    - image: "{{ .Values.image }}"
    - image: nginx:1.27
`
	got := images.Extract(manifests)
	assert.Len(t, got, 1)
	assert.Equal(t, "nginx:1.27", got[0].Ref)
}

func TestExtract_SplitRegistryRepositoryTag(t *testing.T) {
	// Numeric tag (YAML float), registry+repository, and a digest-only entry.
	values := `
controller:
  image:
    registry: registry.k8s.io
    repository: ingress-nginx/controller
    tag: "v1.11.2"
defaultBackend:
  image:
    repository: nginx
    tag: 1.27
admissionWebhooks:
  patch:
    image:
      registry: docker.io
      repository: library/busybox
      digest: sha256:deadbeef
`
	got := images.Extract(values)
	refs := make([]string, 0, len(got))
	for _, img := range got {
		refs = append(refs, img.Ref)
	}
	assert.Equal(t, []string{
		"docker.io/library/busybox@sha256:deadbeef",
		"nginx:1.27",
		"registry.k8s.io/ingress-nginx/controller:v1.11.2",
	}, refs)
}

func TestExtract_SplitFormIgnoresIncompleteBlocks(t *testing.T) {
	// No repository -> not an image; pullPolicy-only block is noise.
	values := `
image:
  pullPolicy: IfNotPresent
  tag: latest
sidecar:
  image:
    repository: ""
`
	got := images.Extract(values)
	assert.Empty(t, got)
}

func TestExtract_MergesMultipleSources(t *testing.T) {
	manifests := `
kind: Pod
spec:
  containers:
    - image: nginx:1.27
`
	values := `
image:
  repository: nginx
  tag: "1.27"
extra:
  image:
    repository: redis
    tag: "7"
`
	got := images.Extract(manifests, values)
	refs := make([]string, 0, len(got))
	for _, img := range got {
		refs = append(refs, img.Ref)
	}
	// nginx:1.27 appears in both sources but is deduplicated.
	assert.Equal(t, []string{"nginx:1.27", "redis:7"}, refs)
}

func TestExtractChart_UntaggedValues(t *testing.T) {
	const argoValues = "global:\n  image:\n    repository: quay.io/argoproj/argocd\n    tag: \"\"\n"
	tests := []struct {
		name      string
		manifests string
		values    []string
		want      []string
	}{
		{
			name:      "dropped when render has a tag",
			manifests: "image: quay.io/argoproj/argocd:v3.2.6\n",
			values:    []string{argoValues},
			want:      []string{"quay.io/argoproj/argocd:v3.2.6"},
		},
		{
			name:      "dropped when render has a digest",
			manifests: "image: quay.io/argoproj/argocd@sha256:abc\n",
			values:    []string{argoValues},
			want:      []string{"quay.io/argoproj/argocd@sha256:abc"},
		},
		{
			name:      "dropped across docker hub shorthand and subcharts",
			manifests: "image: docker.io/bitnami/redis:8\n",
			values:    []string{"a: 1\n", "image:\n  repository: bitnami/redis\n"},
			want:      []string{"docker.io/bitnami/redis:8"},
		},
		{
			name:      "kept when absent from render",
			manifests: "image: nginx:1.27\n",
			values:    []string{argoValues},
			want:      []string{"nginx:1.27", "quay.io/argoproj/argocd"},
		},
		{
			name:      "kept when only values carry a tag",
			manifests: "",
			values:    []string{argoValues, "image: quay.io/argoproj/argocd:v1\n"},
			want:      []string{"quay.io/argoproj/argocd", "quay.io/argoproj/argocd:v1"},
		},
		{
			name:      "kept when the render itself uses it untagged",
			manifests: "a:\n  image: quay.io/argoproj/argocd\nb:\n  image: quay.io/argoproj/argocd:v3.2.6\n",
			values:    []string{argoValues},
			want:      []string{"quay.io/argoproj/argocd", "quay.io/argoproj/argocd:v3.2.6"},
		},
		{
			name:      "other registry and explicit tags are kept",
			manifests: "image: localhost:5000/app/api:v1\n",
			values:    []string{"a:\n  image: ghcr.io/app/api\nb:\n  image: localhost:5000/app/api:latest\nc:\n  image: localhost:5000/app/api\n"},
			want:      []string{"ghcr.io/app/api", "localhost:5000/app/api:latest", "localhost:5000/app/api:v1"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, skipped := images.ExtractChart(tt.manifests, tt.values...)
			assert.Equal(t, tt.want, refsOf(got))
			assert.Empty(t, skipped)
		})
	}
}

func TestExtractChart_CountsSkippedInAllSources(t *testing.T) {
	got, skipped := images.ExtractChart("a: [unclosed", "b: [unclosed", "image: nginx:1\n")
	assert.Equal(t, []string{"nginx:1"}, refsOf(got))
	assert.Len(t, skipped, 2)
}

func TestRetag(t *testing.T) {
	tests := []struct {
		name   string
		ref    string
		prefix string
		want   string
	}{
		{
			name:   "source registry port becomes a path component",
			ref:    "localhost:5000/app/api:v1",
			prefix: "rgy01.domain.local:8443",
			want:   "rgy01.domain.local:8443/localhost-5000/app/api:v1",
		},
		{
			name:   "fully qualified registry",
			ref:    "quay.io/argoproj/argocd:v3.2.6",
			prefix: "rgy01.domain.local",
			want:   "rgy01.domain.local/quay.io/argoproj/argocd:v3.2.6",
		},
		{
			name:   "docker hub official shorthand",
			ref:    "redis:8.2.2-alpine",
			prefix: "rgy01.domain.local",
			want:   "rgy01.domain.local/docker.io/library/redis:8.2.2-alpine",
		},
		{
			name:   "docker hub namespaced shorthand",
			ref:    "mattermost/mattermost-team-edition:10.9.1",
			prefix: "rgy01.domain.local",
			want:   "rgy01.domain.local/docker.io/mattermost/mattermost-team-edition:10.9.1",
		},
		{
			// A digest cannot be a tarball tag, so digest-only refs derive a
			// tag from the digest (never "latest", which collides).
			name:   "digest reference derives tag from digest",
			ref:    "ghcr.io/dexidp/dex@sha256:abcdef",
			prefix: "rgy01.domain.local",
			want:   "rgy01.domain.local/ghcr.io/dexidp/dex:sha256-abcdef",
		},
		{
			// "repo:tag@digest" mirrors to the tag; the digest is dropped.
			name:   "tag and digest keeps the tag",
			ref:    "mattermost/mattermost-team-edition:11.7.2@sha256:fe5312",
			prefix: "rgy01.domain.local",
			want:   "rgy01.domain.local/docker.io/mattermost/mattermost-team-edition:11.7.2",
		},
		{
			name:   "untagged ref falls back to latest",
			ref:    "ghcr.io/dexidp/dex",
			prefix: "rgy01.domain.local",
			want:   "rgy01.domain.local/ghcr.io/dexidp/dex:latest",
		},
		{
			name:   "empty prefix returns normalized ref",
			ref:    "redis:7",
			prefix: "",
			want:   "docker.io/library/redis:7",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, images.Retag(tt.ref, tt.prefix))
		})
	}
}

func TestRetag_DigestOnlyRefsDoNotCollide(t *testing.T) {
	first := images.Retag("ghcr.io/dexidp/dex@sha256:"+strings.Repeat("a", 64), "rgy")
	second := images.Retag("ghcr.io/dexidp/dex@sha256:"+strings.Repeat("b", 64), "rgy")
	assert.NotEqual(t, first, second)
}

func TestPullRef(t *testing.T) {
	tests := []struct {
		name string
		ref  string
		want string
	}{
		{
			name: "tag only",
			ref:  "quay.io/argoproj/argocd:v3.2.6",
			want: "quay.io/argoproj/argocd:v3.2.6",
		},
		{
			name: "digest preferred over tag",
			ref:  "mattermost/mattermost-team-edition:11.7.2@sha256:fe5312",
			want: "docker.io/mattermost/mattermost-team-edition@sha256:fe5312",
		},
		{
			name: "digest only",
			ref:  "ghcr.io/dexidp/dex@sha256:abcdef",
			want: "ghcr.io/dexidp/dex@sha256:abcdef",
		},
		{
			name: "docker hub shorthand expands",
			ref:  "redis:7",
			want: "docker.io/library/redis:7",
		},
		{
			name: "untagged shorthand",
			ref:  "redis",
			want: "docker.io/library/redis",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, images.PullRef(tt.ref))
		})
	}
}

func TestValidRef(t *testing.T) {
	digest64 := "sha256:" + strings.Repeat("a", 64)
	tests := []struct {
		ref  string
		want bool
	}{
		{ref: "nginx:1.27", want: true},
		{ref: "quay.io/argoproj/argocd:v2", want: true},
		{ref: "redis@" + digest64, want: true},
		{ref: "", want: false},
		{ref: "not a ref", want: false},
		{ref: "{{ .Values.image }}", want: false},
		{ref: "a\nb", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.ref, func(t *testing.T) {
			assert.Equal(t, tt.want, images.ValidRef(tt.ref))
		})
	}
}

func TestUnpinned(t *testing.T) {
	digest64 := "sha256:" + strings.Repeat("a", 64)
	tests := []struct {
		ref  string
		want bool
	}{
		{ref: "nginx", want: true},
		{ref: "nginx:latest", want: true},
		{ref: "nginx:1.27", want: false},
		{ref: "redis@" + digest64, want: false},
		{ref: "nginx:latest@" + digest64, want: false},
		{ref: "not a ref", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.ref, func(t *testing.T) {
			assert.Equal(t, tt.want, images.Unpinned(tt.ref))
		})
	}
}

func refsOf(list []images.Image) []string {
	refs := make([]string, 0, len(list))
	for _, img := range list {
		refs = append(refs, img.Ref)
	}
	return refs
}

func TestExtract_DuplicateKeyDocDoesNotDropLaterDocs(t *testing.T) {
	manifests := `
spec:
  image: one:1
---
metadata:
  labels:
    app: a
    app: b
spec:
  image: two:2
---
spec:
  image: three:3
`
	assert.Equal(t, []string{"one:1", "three:3", "two:2"}, refsOf(images.Extract(manifests)))
}

func TestExtract_DuplicateImageKeyLastWins(t *testing.T) {
	source := `
spec:
  image: old:1
  image: new:2
`
	assert.Equal(t, []string{"new:2"}, refsOf(images.Extract(source)))
}

func TestExtract_MergeKeysStillResolve(t *testing.T) {
	source := `
base: &b
  image: four:4
use:
  <<: *b
`
	assert.Equal(t, []string{"four:4"}, refsOf(images.Extract(source)))
}

func TestExtract_SyntaxErrorStopsOnlyThatSource(t *testing.T) {
	got := images.Extract("a: [unclosed", "spec:\n  image: five:5\n")
	assert.Equal(t, []string{"five:5"}, refsOf(got))
}

func TestExtract_NonStringMapKeysStillMatchImage(t *testing.T) {
	// yaml.v3 decodes a map with a non-string key as map[any]any.
	source := "ports:\n  80: http\nimage: nginx:1.27\n"
	assert.Equal(t, []string{"nginx:1.27"}, refsOf(images.Extract(source)))
}

func TestExtractChecked_CountsSkippedDocs(t *testing.T) {
	tests := []struct {
		name        string
		source      string
		wantRefs    []string
		wantSkipped []string // one fragment per skipped document
	}{
		{
			name:     "clean stream skips nothing",
			source:   "spec:\n  image: one:1\n---\nspec:\n  image: two:2\n",
			wantRefs: []string{"one:1", "two:2"},
		},
		{
			name:        "syntax error in doc 2 loses only doc 2",
			source:      "spec:\n  image: one:1\n---\nspec: [\n---\nspec:\n  image: three:3\n",
			wantRefs:    []string{"one:1", "three:3"},
			wantSkipped: []string{"document 2: yaml: "},
		},
		{
			name:        "every broken document is reported by its template",
			source:      "---\n# Source: app/templates/a.yaml\nx: [\n---\n# Source: app/templates/b.yaml\nimage: b:2\n---\n# Source: app/templates/c.yaml\nx: \"open\n--- # last\nimage: d:4\n",
			wantRefs:    []string{"b:2", "d:4"},
			wantSkipped: []string{"app/templates/a.yaml: yaml: ", "app/templates/c.yaml: yaml: "},
		},
		{
			// helm template accepts this one: it only parses up to "...".
			name:        "garbage after a document end marker",
			source:      "# Source: app/templates/a.yaml\nimage: a:1\n...\nx: [\n---\nimage: b:2\n",
			wantRefs:    []string{"a:1", "b:2"},
			wantSkipped: []string{"app/templates/a.yaml: yaml: "},
		},
		{
			name:        "document that parses but cannot be converted",
			source:      "image: a:1\n---\n# Source: app/templates/b.yaml\nx:\n  <<: 3\n---\nimage: c:3\n",
			wantRefs:    []string{"a:1", "c:3"},
			wantSkipped: []string{"app/templates/b.yaml: yaml: "},
		},
		{
			name:        "CRLF line endings",
			source:      "image: a:1\r\n---\r\nx: [\r\n---\r\nimage: c:3\r\n",
			wantRefs:    []string{"a:1", "c:3"},
			wantSkipped: []string{"document 2: yaml: "},
		},
		{
			name:        "dashes inside a block scalar do not split",
			source:      "data: |\n  ---\n  image: no:1\nimage: a:1\n---\nx: [\n",
			wantRefs:    []string{"a:1"},
			wantSkipped: []string{"document 2: yaml: "},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, skipped := images.ExtractChecked(tt.source)
			assert.Equal(t, tt.wantRefs, refsOf(got))
			require.Len(t, skipped, len(tt.wantSkipped))
			for i, want := range tt.wantSkipped {
				assert.Contains(t, skipped[i], want)
			}
		})
	}
}
