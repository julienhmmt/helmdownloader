package tui

import "charm.land/lipgloss/v2"

// reviewViewport returns the first visible index and number of image rows that
// fit in the review body for the current terminal height.
func (m model) reviewViewport() (start, visible int) {
	if m.width == 0 || m.height == 0 {
		visible = 20 // tests / pre-WindowSizeMsg
	} else {
		title, subtitle, help := m.reviewTitle()
		visible = m.bodyHeight(title, subtitle, help) - 2 // ↑/↓ markers
		if !m.compact() {
			visible -= 2 // destination line and its spacer
		}
		if skipped := len(m.prepared.SkippedDocuments); skipped > 0 {
			visible -= lipgloss.Height(m.styles.errorMsg.Width(m.contentWidth()).Render(skippedDocumentsWarning(skipped)))
		}
		visible = max(1, visible)
	}
	n := len(m.reviewImages)
	if n == 0 {
		return 0, 0
	}
	if visible > n {
		visible = n
	}
	start = m.reviewOffset
	if start < 0 {
		start = 0
	}
	if start > n-visible {
		start = n - visible
	}
	return start, visible
}

// ensureReviewCursorVisible scrolls reviewOffset so reviewCursor stays inside
// the visible window after navigation or list mutations.
func (m *model) ensureReviewCursorVisible() {
	if len(m.reviewImages) == 0 {
		m.reviewCursor = 0
		m.reviewOffset = 0
		return
	}
	if m.reviewCursor < 0 {
		m.reviewCursor = 0
	}
	if m.reviewCursor >= len(m.reviewImages) {
		m.reviewCursor = len(m.reviewImages) - 1
	}
	_, visible := m.reviewViewport()
	if m.reviewCursor < m.reviewOffset {
		m.reviewOffset = m.reviewCursor
	}
	if m.reviewCursor >= m.reviewOffset+visible {
		m.reviewOffset = m.reviewCursor - visible + 1
	}
	if m.reviewOffset < 0 {
		m.reviewOffset = 0
	}
}

// reviewFrameInnerWidth returns the content width inside the review frame
// (panel width minus border and horizontal padding).
func (m model) reviewFrameInnerWidth() int {
	return m.contentWidth()
}

// reviewRowWidth is the full width of a review checklist row (for full-line hover).
func (m model) reviewRowWidth() int {
	return m.reviewFrameInnerWidth()
}

// reviewInnerWidth returns the max display width available for an image ref.
func (m model) reviewInnerWidth() int {
	// "▸ " (2) + "[x]" (3) + space (1) = 6 prefix cells before the ref.
	return max(10, m.reviewFrameInnerWidth()-6)
}

// truncateMiddle shortens s so its display width is at most maxW, replacing
// the middle with an ellipsis. Returns s unchanged when it already fits.
func truncateMiddle(s string, maxW int) string {
	if maxW <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= maxW {
		return s
	}
	if maxW <= 1 {
		return "…"
	}
	keep := maxW - 1
	left := keep / 2
	right := keep - left
	runes := []rune(s)
	if left+right >= len(runes) {
		return s
	}
	return string(runes[:left]) + "…" + string(runes[len(runes)-right:])
}
