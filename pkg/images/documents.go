package images

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/julienhmmt/helmdownloader/pkg/sanitize"
)

// documentMarker matches a YAML document start marker: "---" at column 0
// followed by whitespace or the end of the input. YAML forbids that sequence
// inside any scalar, so splitting on it never cuts a valid document in two.
var documentMarker = regexp.MustCompile(`(?m)^---(?:[ \t\r\n]|\z)`)

// sourceComment matches the "# Source: chart/templates/x.yaml" line that
// helm template writes above each rendered manifest.
var sourceComment = regexp.MustCompile(`(?m)^# Source: (\S+)`)

// decodeDocuments decodes every YAML document in source and describes each one
// that could not be read. A syntax error stops yaml.v3 for the rest of a
// stream, so a source that has one is split at its document markers and each
// part is decoded on its own: a broken document then only loses itself.
func decodeDocuments(source string) (docs []any, skipped []string) {
	docs, skipped, err := decodeStream(source)
	if err == nil {
		return docs, skipped
	}
	docs, skipped = nil, nil
	for index, part := range splitDocuments(source) {
		partDocs, partSkipped, err := decodeStream(part)
		docs = append(docs, partDocs...)
		skipped = append(skipped, partSkipped...)
		if err != nil {
			skipped = append(skipped, describeSkipped(part, index+1, err))
		}
	}
	return docs, skipped
}

// decodeStream decodes documents from source until its end or the first syntax
// error, which is returned. A document that parses but cannot be converted is
// reported in skipped and does not stop the stream.
func decodeStream(source string) (docs []any, skipped []string, err error) {
	decoder := yaml.NewDecoder(strings.NewReader(source))
	for number := 1; ; number++ {
		// Decode into a Node first: this skips yaml.v3's duplicate-key check,
		// which would otherwise reject documents that Kubernetes accepts.
		var node yaml.Node
		err := decoder.Decode(&node)
		if errors.Is(err, io.EOF) {
			return docs, skipped, nil
		}
		if err != nil {
			return docs, skipped, err
		}
		dropDuplicateKeys(&node)
		var doc any
		if err := node.Decode(&doc); err != nil {
			skipped = append(skipped, describeSkipped(nodeComments(&node), number, err))
			continue
		}
		docs = append(docs, doc)
	}
}

// splitDocuments cuts source before every document start marker.
func splitDocuments(source string) []string {
	var parts []string
	start := 0
	for _, marker := range documentMarker.FindAllStringIndex(source, -1) {
		if marker[0] > start {
			parts = append(parts, source[start:marker[0]])
		}
		start = marker[0]
	}
	return append(parts, source[start:])
}

// nodeComments returns the comments above a document, where helm records the
// template it came from.
func nodeComments(node *yaml.Node) string {
	comments := node.HeadComment
	for len(node.Content) > 0 {
		node = node.Content[0]
		comments += "\n" + node.HeadComment
	}
	return comments
}

// describeSkipped renders a one-line description of an unreadable document,
// named after its helm template when text carries a source comment and after
// its position otherwise.
func describeSkipped(text string, number int, err error) string {
	name := fmt.Sprintf("document %d", number)
	if match := sourceComment.FindStringSubmatch(text); match != nil {
		name = match[1]
	}
	return sanitize.Line(name + ": " + strings.Join(strings.Fields(err.Error()), " "))
}
