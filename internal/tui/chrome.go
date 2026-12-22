package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// maxFrameWidth caps the bordered panel so content stays readable on wide
// terminals; on narrow ones the panel shrinks to fit.
const maxFrameWidth = 100

// compactHeight is the terminal height under which vertical padding and blank
// separators are dropped so the body keeps as many rows as possible.
const compactHeight = 22

// frameChromeWidth is the border (2) plus horizontal padding (4) of the panel.
const frameChromeWidth = 6

// stepNames labels the stages of the download flow shown in the header.
var stepNames = []string{"Search", "Chart", "Version", "Images", "Download", "Done"}

func (m model) compact() bool { return m.height > 0 && m.height < compactHeight }

// frameWidth is the outer width of the panel, border included.
func (m model) frameWidth() int {
	if m.width <= 0 {
		return 80
	}
	return max(frameChromeWidth+10, min(maxFrameWidth, m.width-2))
}

// contentWidth is the number of cells available to screen content.
func (m model) contentWidth() int { return m.frameWidth() - frameChromeWidth }

// frame wraps screen content in the app's bordered panel and centers it in the
// terminal when the window size is known.
func (m model) frame(body string) string {
	style := m.styles.frame.Width(m.frameWidth())
	if m.compact() {
		style = style.Padding(0, 2)
	}
	boxed := style.Render(body)
	if m.width <= 0 || m.height <= 0 {
		return boxed
	}
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, boxed)
}

// screenStep maps a screen to its position in the download flow.
func (m model) screenStep(s state) int {
	switch s {
	case stateSearch:
		return 0
	case stateSearching:
		if m.errStep == "versions" {
			return 2
		}
		return 0
	case stateResults, stateFilterInput:
		return 1
	case stateVersions, statePreparing:
		return 2
	case stateReview, stateAddImage, stateSaveImages, stateSavingImages:
		return 3
	case stateDownloading, stateDownloadReview, stateBundling:
		return 4
	case stateDone:
		return 5
	case stateThemeMenu:
		if m.themeMenuReturn != stateThemeMenu {
			return m.screenStep(m.themeMenuReturn)
		}
	}
	return -1
}

// stepper renders the breadcrumb of the flow, falling back to "n/6 name" when
// the full trail does not fit.
func (m model) stepper() string {
	current := m.screenStep(m.state)
	brand := m.styles.title.Render("HelmDownloader")
	if current < 0 {
		return brand
	}
	parts := make([]string, len(stepNames))
	for i, name := range stepNames {
		switch {
		case i < current:
			parts[i] = m.styles.checked.Render(name)
		case i == current:
			parts[i] = m.styles.selected.Underline(true).Render(name)
		default:
			parts[i] = m.styles.faint.Render(name)
		}
	}
	trail := strings.Join(parts, m.styles.faint.Render(" › "))
	width := m.contentWidth()
	if gap := width - lipgloss.Width(brand) - lipgloss.Width(trail); gap >= 2 {
		return brand + m.styles.primary.Render(strings.Repeat(" ", gap)) + trail
	}
	if lipgloss.Width(trail) <= width {
		return trail
	}
	short := m.styles.selected.Render(stepNames[current]) +
		m.styles.faint.Render(" · step "+string(rune('1'+current))+"/6")
	return ansi.Truncate(short, width, "…")
}

func (m model) header(title, subtitle string) string {
	width := m.contentWidth()
	parts := []string{m.stepper()}
	if !m.compact() {
		parts = append(parts, m.styles.faint.Render(strings.Repeat("─", width)))
	}
	if title != "" {
		parts = append(parts, m.styles.title.Render(ansi.Truncate(title, width, "…")))
	}
	if subtitle != "" {
		parts = append(parts, m.styles.subtitle.Render(ansi.Truncate(subtitle, width, "…")))
	}
	return strings.Join(parts, "\n")
}

func (m model) footer(help string) string {
	var parts []string
	if m.status != "" {
		parts = append(parts, m.statusStyle().Width(m.contentWidth()).Render(m.status))
	}
	if help != "" {
		parts = append(parts, m.renderHelp(help))
	}
	sep := "\n\n"
	if m.compact() {
		sep = "\n"
	}
	return strings.Join(parts, sep)
}

// bodyHeight is the number of rows left for the body of a screen. It returns a
// generous default before the terminal size is known.
func (m model) bodyHeight(title, subtitle, help string) int {
	if m.height <= 0 {
		return 40
	}
	used := 2 + lipgloss.Height(m.header(title, subtitle)) // border + header
	if footer := m.footer(help); footer != "" {
		used += lipgloss.Height(footer)
	}
	if !m.compact() {
		used += 4 // vertical padding and the two blank separators
	}
	return max(1, m.height-used)
}

// screen composes a panel: flow header, title, optional subtitle, a body clipped
// to the terminal, soft status feedback and a key help footer.
func (m model) screen(title, subtitle, body, help string) string {
	// Wrap first so the clipping below counts real rows.
	body = lipgloss.NewStyle().Width(m.contentWidth()).Render(body)
	lines := strings.Split(body, "\n")
	if h := m.bodyHeight(title, subtitle, help); len(lines) > h {
		lines = append(lines[:max(0, h-1)], m.styles.faint.Render("…"))
	}
	parts := []string{m.header(title, subtitle)}
	if !m.compact() {
		parts = append(parts, "")
	}
	parts = append(parts, strings.Join(lines, "\n"))
	if footer := m.footer(help); footer != "" {
		if !m.compact() {
			parts = append(parts, "")
		}
		parts = append(parts, footer)
	}
	return m.frame(strings.Join(parts, "\n"))
}
