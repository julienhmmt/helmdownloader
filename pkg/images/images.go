// Package images extracts container image references from rendered Helm
// manifests and computes their retagged names for a private registry.
package images

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/google/go-containerregistry/pkg/name"
	"gopkg.in/yaml.v3"
)

// Image is a single container image reference discovered in a chart.
type Image struct {
	// Ref is the original, fully-qualified reference, e.g.
	// "quay.io/argoproj/argocd:v3.2.6".
	Ref string
	// Selected indicates whether the user wants to include it in the bundle.
	Selected bool
}

// Extract parses one or more YAML sources (rendered manifests and/or a chart's
// values.yaml) and returns the unique, sorted set of image references found
// under any "image" key. Each source may contain multiple YAML documents.
func Extract(sources ...string) []Image {
	found, _ := ExtractChecked(sources...)
	return found
}

// ExtractChecked is Extract that also returns how many YAML documents could not
// be decoded and were skipped, so callers can surface possible image loss.
// shortcut: a syntax error ends the rest of its source (yaml.v3 cannot resync),
// so later documents in that source are not recovered; upgrade if that changes.
func ExtractChecked(sources ...string) ([]Image, int) {
	seen, skipped := scanSources(sources...)
	return sortedImages(seen), skipped
}

// ExtractChart is ExtractChecked for a chart: manifests is the rendered output
// and values are the chart's values.yaml files. Values often leave the tag empty
// (`tag: ""`) for the template to fill in, so an untagged reference found only
// in values is dropped when the render pins the same repository to a tag or
// digest. Any other untagged reference is kept.
func ExtractChart(manifests string, values ...string) ([]Image, int) {
	seen, skipped := scanSources(manifests)
	pinned := map[string]struct{}{}
	for ref := range seen {
		if repo, tag, digest := splitRef(ref); tag != "" || digest != "" {
			pinned[normalizeName(repo)] = struct{}{}
		}
	}
	declared, valuesSkipped := scanSources(values...)
	for ref := range declared {
		if repo, tag, digest := splitRef(ref); tag == "" && digest == "" {
			if _, ok := pinned[normalizeName(repo)]; ok {
				continue
			}
		}
		seen[ref] = struct{}{}
	}
	return sortedImages(seen), skipped + valuesSkipped
}

// scanSources collects the image references of every YAML document in sources
// and counts the documents that could not be decoded.
func scanSources(sources ...string) (map[string]struct{}, int) {
	seen := map[string]struct{}{}
	skipped := 0
	for _, source := range sources {
		decoder := yaml.NewDecoder(strings.NewReader(source))
		for {
			// Decode into a Node first: this skips yaml.v3's duplicate-key
			// check, which would otherwise abort the stream and silently drop
			// every later document's images.
			var node yaml.Node
			err := decoder.Decode(&node)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				skipped++
				break // syntax error: the parser cannot resync
			}
			dropDuplicateKeys(&node)
			var doc any
			if err := node.Decode(&doc); err != nil {
				skipped++
				continue // skip only this document
			}
			collectImages(doc, seen)
		}
	}
	return seen, skipped
}

// sortedImages returns the references in seen as selected images, sorted.
func sortedImages(seen map[string]struct{}) []Image {
	refs := make([]string, 0, len(seen))
	for ref := range seen {
		refs = append(refs, ref)
	}
	sort.Strings(refs)
	result := make([]Image, 0, len(refs))
	for _, ref := range refs {
		result = append(result, Image{Ref: ref, Selected: true})
	}
	return result
}

// dropDuplicateKeys removes earlier occurrences of a repeated mapping key so
// the last one wins, matching how Kubernetes and Helm read such documents.
// yaml.v3 refuses to decode a mapping with duplicate keys.
func dropDuplicateKeys(n *yaml.Node) {
	if n.Kind == yaml.MappingNode {
		last := map[string]int{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			if k := n.Content[i]; k.Kind == yaml.ScalarNode && k.Value != "<<" {
				last[k.Value] = i
			}
		}
		kept := make([]*yaml.Node, 0, len(n.Content))
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i]
			if k.Kind == yaml.ScalarNode && k.Value != "<<" && last[k.Value] != i {
				continue
			}
			kept = append(kept, k, n.Content[i+1])
		}
		n.Content = kept
	}
	for _, child := range n.Content {
		dropDuplicateKeys(child)
	}
}

// collectImages walks an arbitrary YAML node, recording image references held
// by keys named "image". An image value may be a plain string
// ("nginx:1.27") or a map of split fields commonly used in chart values:
//
//	image:
//	  registry: docker.io
//	  repository: nginx
//	  tag: "1.27"
//	  digest: sha256:...
func collectImages(node any, seen map[string]struct{}) {
	switch typed := node.(type) {
	case map[string]any:
		for key, value := range typed {
			collectMapEntry(key, value, seen)
		}
	case map[any]any:
		// yaml.v3 yields this form when a key is not a string (e.g. "80: http").
		for key, value := range typed {
			collectMapEntry(fmt.Sprint(key), value, seen)
		}
	case []any:
		for _, item := range typed {
			collectImages(item, seen)
		}
	}
}

// collectMapEntry records value when key is "image", then recurses into value.
func collectMapEntry(key string, value any, seen map[string]struct{}) {
	if strings.EqualFold(key, "image") {
		switch v := value.(type) {
		case string:
			if isImageRef(v) {
				seen[v] = struct{}{}
			}
		case map[string]any:
			if ref, ok := assembleImageRef(v); ok {
				seen[ref] = struct{}{}
			}
		}
	}
	collectImages(value, seen)
}

// assembleImageRef builds a reference from the split-field form of an image
// definition. repository is required; registry, tag, and digest are optional.
// A digest takes precedence over a tag when both are present.
func assembleImageRef(m map[string]any) (string, bool) {
	repository := scalarString(m["repository"])
	if repository == "" {
		return "", false
	}
	ref := repository
	if registry := scalarString(m["registry"]); registry != "" {
		ref = strings.TrimRight(registry, "/") + "/" + strings.TrimLeft(repository, "/")
	}
	if digest := scalarString(m["digest"]); digest != "" {
		if !strings.Contains(digest, ":") {
			digest = "sha256:" + digest
		}
		ref += "@" + digest
	} else if tag := scalarString(m["tag"]); tag != "" {
		ref += ":" + tag
	}
	if !isImageRef(ref) {
		return "", false
	}
	return ref, true
}

// scalarString renders a YAML scalar (string, int, float, bool) as a trimmed
// string. Tags are frequently unquoted numbers like 1.27 that YAML decodes as
// floats, so non-string scalars are stringified rather than ignored.
func scalarString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(t)
	case bool:
		return fmt.Sprintf("%t", t)
	case int, int64, float64:
		return strings.TrimSpace(fmt.Sprintf("%v", t))
	default:
		return ""
	}
}

// isImageRef applies light heuristics to reject values that are clearly not
// image references (empty strings, templated leftovers, plain words).
func isImageRef(ref string) bool {
	ref = strings.TrimSpace(ref)
	if ref == "" || strings.ContainsAny(ref, " \t\n{}") {
		return false
	}
	// A real reference carries a tag, a digest, or a registry path separator.
	return strings.Contains(ref, ":") || strings.Contains(ref, "@") || strings.Contains(ref, "/")
}

// ValidRef reports whether ref is acceptable as a container image reference
// for pull/retag. It applies the same light heuristics as discovery, then
// rejects refs that cannot be normalized for pull (name.ParseReference).
// Discovery (Extract) stays best-effort and does not call ValidRef.
func ValidRef(ref string) bool {
	ref = strings.TrimSpace(ref)
	if !isImageRef(ref) {
		return false
	}
	_, err := name.ParseReference(PullRef(ref), name.WeakValidation)
	return err == nil
}

// Unpinned reports whether ref does not pin to a specific immutable tag: the
// reference carries no digest and either no explicit tag or the mutable
// "latest" tag. Invalid refs return false (ValidRef covers rejection).
func Unpinned(ref string) bool {
	ref = strings.TrimSpace(ref)
	if _, err := name.ParseReference(PullRef(ref), name.WeakValidation); err != nil {
		return false
	}
	_, tag, digest := splitRef(ref)
	if digest != "" {
		return false
	}
	return tag == "" || tag == defaultTag
}

// defaultTag is used for the destination tag when a source reference carries no
// tag (e.g. it is pinned only by digest). A docker-style tarball must be tagged,
// and a digest cannot serve as a tag, so we fall back to "latest".
const defaultTag = "latest"

// splitRef separates an image reference into its repository name, tag, and
// digest. The tag and digest are returned without their ":"/"@" separators and
// are empty when absent. A reference may carry a tag, a digest, or both
// ("repo:tag@sha256:..."); the digest is parsed first so a registry port colon
// is not mistaken for a tag separator.
func splitRef(ref string) (repo, tag, digest string) {
	repo = strings.TrimSpace(ref)
	if at := strings.Index(repo, "@"); at >= 0 {
		digest = repo[at+1:]
		repo = repo[:at]
	}
	if colon := strings.LastIndex(repo, ":"); colon >= 0 && !strings.Contains(repo[colon+1:], "/") {
		tag = repo[colon+1:]
		repo = repo[:colon]
	}
	return repo, tag, digest
}

// normalizeName expands Docker Hub shorthand in a repository name into a
// fully-qualified name, e.g. "redis" => "docker.io/library/redis" and
// "mattermost/app" => "docker.io/mattermost/app". Names that already carry a
// registry host are returned unchanged.
func normalizeName(name string) string {
	first, _, _ := strings.Cut(name, "/")
	hasRegistry := strings.ContainsAny(first, ".:") || first == "localhost"
	if !hasRegistry {
		if !strings.Contains(name, "/") {
			name = "library/" + name
		}
		name = "docker.io/" + name
	}
	return name
}

// PullRef returns the canonical reference used to pull an image. A digest is
// preferred over a tag for precision, and the two are never combined because
// registry clients reject "repo:tag@digest". Docker Hub shorthand is expanded.
func PullRef(ref string) string {
	repo, tag, digest := splitRef(ref)
	repo = normalizeName(repo)
	switch {
	case digest != "":
		return repo + "@" + digest
	case tag != "":
		return repo + ":" + tag
	default:
		return repo
	}
}

// Retag computes the destination reference for an image when mirrored behind
// prefix. The original registry path is preserved so the layout is predictable,
// e.g. prefix="rgy01.domain.local" + "quay.io/argoproj/argocd:v3.2.6"
// => "rgy01.domain.local/quay.io/argoproj/argocd:v3.2.6".
// Docker Hub shorthand like "redis:8" is normalized to "docker.io/library/...".
//
// The destination is always a tag reference: a tarball cannot be tagged by
// digest, so a digest-only ref derives its tag from the digest (sha256-<hex>),
// which keeps distinct digests distinct. A ref with neither falls back to
// "latest". A "repo:tag@digest" source mirrors to "prefix/repo:tag".
func Retag(ref, prefix string) string {
	repo, tag, digest := splitRef(ref)
	repo = normalizeName(repo)
	switch {
	case tag != "":
	case digest != "":
		tag = strings.ReplaceAll(digest, ":", "-")
	default:
		tag = defaultTag
	}
	dest := repo + ":" + tag
	prefix = strings.TrimRight(prefix, "/")
	if prefix == "" {
		return dest
	}
	return prefix + "/" + dest
}
