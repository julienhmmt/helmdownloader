package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/julienhmmt/helmdownloader/pkg/config"
	"github.com/julienhmmt/helmdownloader/pkg/images"
	"github.com/julienhmmt/helmdownloader/pkg/pipeline"
)

// View renders the current screen, declaring the alt screen via the v2 tea.View.
func (m model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	// Forced light/dark paint a matching terminal background so the palette
	// stays readable when the host terminal theme differs.
	if bg := themeBackground(m.cfg.Theme); bg != nil {
		v.BackgroundColor = bg
	}
	return v
}

// render returns the content string for the active screen.
func (m model) render() string {
	switch m.state {
	case stateSearch:
		return m.viewSearch()
	case stateSearching, statePreparing:
		return m.viewBusy()
	case stateResults:
		return m.viewResults()
	case stateFilterInput:
		return m.viewFilterInput()
	case stateVersions:
		return m.viewVersions()
	case stateReview:
		return m.viewReview()
	case stateAddImage:
		return m.viewAddImage()
	case stateSaveImages, stateSavingImages:
		return m.viewSaveImages()
	case stateDownloading:
		return m.viewDownloading()
	case stateDownloadReview:
		return m.viewDownloadReview()
	case stateBundling:
		return m.viewBundling()
	case stateDone:
		return m.viewDone()
	case stateError:
		return m.viewError()
	case stateThemeMenu:
		return m.viewThemeMenu()
	}
	return ""
}

// viewSearch renders the search prompt.
func (m model) viewSearch() string {
	return m.screen("Search ArtifactHub for a Helm chart:", "The chart and its images are bundled for airgapped use", m.search.View(), "enter search · ctrl+t themes · esc quit")
}

// viewBusy renders a centered spinner with a contextual label and cancel help.
func (m model) viewBusy() string {
	label := fmt.Sprintf("Searching ArtifactHub for %q…", m.search.Value())
	switch {
	case m.state == statePreparing:
		label = fmt.Sprintf("Pulling and rendering %s %s…", m.selectedPkg.Name, m.selectedVersion)
	case m.errStep == "versions":
		label = fmt.Sprintf("Fetching versions of %s…", m.selectedPkg.Name)
	}
	return m.screen("", "", m.spinnerLine(label), "esc cancel · ctrl+c quit")
}

func (m model) spinnerLine(label string) string {
	return fmt.Sprintf("%s %s", m.spinner.View(), m.styles.primary.Render(label))
}

const (
	resultsHelp  = "enter select · esc back · / filter · s sort · o order · f filter field · F filter value · tab next value · ctrl+t themes"
	versionsHelp = "enter select · / filter · esc back · ctrl+t themes"
)

func (m model) resultsSubtitle() string {
	line := m.sortFilterStatus()
	if m.results.FilterState() == list.FilterApplied {
		line = fmt.Sprintf("/%s · ", m.results.FilterValue()) + line
	}
	return line
}

// viewResults renders the chart list.
func (m model) viewResults() string {
	m.sizeLists()
	body := m.results.View()
	if len(m.results.Items()) == 0 {
		body = m.styles.muted.Render("No chart to show. Change the filter (f) or press esc to search again.")
	}
	return m.screen("Choose a chart", m.resultsSubtitle(), body, resultsHelp)
}

// viewVersions renders the version list.
func (m model) viewVersions() string {
	m.sizeLists()
	body := m.versions.View()
	if len(m.versions.Items()) == 0 {
		body = m.styles.muted.Render("No version published for this chart.")
	}
	return m.screen("Choose a version", m.selectedPkg.Name, body, versionsHelp)
}

// renderHelp wraps "key label" segments to the panel width, each key in the
// accent color and its label muted so the footer recedes.
func (m model) renderHelp(help string) string {
	width := m.contentWidth()
	sep := m.styles.faint.Render(" · ")
	var lines []string
	line := ""
	for _, seg := range strings.Split(strings.ReplaceAll(help, "\n", " · "), " · ") {
		key, label, found := strings.Cut(seg, " ")
		part := m.styles.selected.Render(key)
		if found {
			part += m.styles.help.Render(" " + label)
		}
		switch {
		case line == "":
			line = part
		case lipgloss.Width(line)+3+lipgloss.Width(part) <= width:
			line += sep + part
		default:
			lines = append(lines, line)
			line = part
		}
	}
	lines = append(lines, line)
	// On short terminals the footer must not starve the body; keys are listed
	// most important first.
	if m.compact() {
		lines = lines[:min(len(lines), max(1, m.height/8))]
	}
	return strings.Join(lines, "\n")
}

// sortFilterStatus renders the current sort and filter settings as one line.
func (m model) sortFilterStatus() string {
	filterPart := "filter: off"
	if m.filterField != filterNone {
		value := m.filterValue
		if value == "" {
			value = "(any)"
		}
		filterPart = fmt.Sprintf("filter: %s=%q", filterFieldLabel(m.filterField), value)
	}
	return fmt.Sprintf("%d shown · sort: %s%s · %s", len(m.visiblePackages()), sortFieldLabel(m.sortField), sortDirSymbol(m.sortDir), filterPart)
}

// viewFilterInput renders the filter substring entry prompt.
func (m model) viewFilterInput() string {
	title := fmt.Sprintf("Filter by %s", filterFieldLabel(m.filterField))
	return m.screen(title, "type a substring, tab to cycle values", m.filter.View(),
		"enter apply · tab cycle · esc cancel")
}

const (
	reviewHelp      = "enter download · space toggle · esc back · a add · d delete · A all · N none · i invert · e save review · ctrl+t themes"
	emptyReviewHelp = "enter bundle chart (no images) · a add · e save review · esc back · ctrl+t themes"
)

func (m model) reviewTitle() (title, subtitle, help string) {
	title = fmt.Sprintf("Images · %s %s", m.selectedPkg.Name, m.selectedVersion)
	subtitle = fmt.Sprintf("%d selected of %d", m.countSelected(), len(m.reviewImages))
	help = reviewHelp
	if len(m.reviewImages) == 0 {
		help = emptyReviewHelp
	}
	return title, subtitle, help
}

func (m model) reviewMeta() string {
	prefix := "no registry prefix"
	if m.cfg.RegistryPrefix != "" {
		prefix = "prefix " + m.cfg.RegistryPrefix
	}
	line := fmt.Sprintf("%s · %s · out %s", m.cfg.Platform, prefix, m.cfg.OutputDir)
	return m.styles.muted.Render(truncateMiddle(line, m.contentWidth()))
}

// viewReview renders the image checklist inside the app frame. Only a window
// of rows is drawn so large charts remain navigable on short terminals.
func (m model) viewReview() string {
	title, subtitle, help := m.reviewTitle()
	var rows []string
	if skipped := len(m.prepared.SkippedDocuments); skipped > 0 {
		rows = append(rows, m.styles.errorMsg.Width(m.contentWidth()).Render(skippedDocumentsWarning(skipped)))
	}
	if len(m.reviewImages) == 0 {
		rows = append(rows, m.styles.muted.Width(m.contentWidth()).Render("No images in the review list. Press enter to bundle the chart alone (e.g. CRDs/manifests), or 'a' to add an image manually."))
	} else {
		start, visible := m.reviewViewport()
		end := min(start+visible, len(m.reviewImages))
		refWidth := m.reviewInnerWidth()
		if start > 0 {
			rows = append(rows, m.styles.faint.Render(fmt.Sprintf("↑ %d more", start)))
		}
		for index := start; index < end; index++ {
			img := m.reviewImages[index]
			cursor := "  "
			if index == m.reviewCursor {
				cursor = "▸ "
			}
			box := "[ ]"
			if img.Selected {
				box = "[x]"
			}
			marker := ""
			if images.Unpinned(img.Ref) {
				marker = " ⚠ latest"
			}
			ref := truncateMiddle(img.Ref, refWidth-lipgloss.Width(marker))
			line := fmt.Sprintf("%s%s %s", cursor, box, ref)
			switch {
			case index == m.reviewCursor:
				// Full-width soft wash — Width pads trailing cells so the
				// bar spans the whole row, not just the character run.
				line = m.styles.hover.Width(m.reviewRowWidth()).Render(line + marker)
			case img.Selected:
				line = m.styles.primary.Render(cursor) + m.styles.checked.Render(box) + m.styles.primary.Render(" "+ref) + m.styles.errorMsg.Render(marker)
			default:
				line = m.styles.muted.Render(line) + m.styles.errorMsg.Render(marker)
			}
			rows = append(rows, line)
		}
		if end < len(m.reviewImages) {
			rows = append(rows, m.styles.faint.Render(fmt.Sprintf("↓ %d more", len(m.reviewImages)-end)))
		}
	}
	if !m.compact() {
		rows = append(rows, "", m.reviewMeta())
	}
	return m.screen(title, subtitle, strings.Join(rows, "\n"), help)
}

// viewAddImage renders the manual image entry prompt.
func (m model) viewAddImage() string {
	return m.screen("Add an image reference", "Format: registry/repository:tag or @sha256 digest", m.addInput.View(), "enter add · esc cancel · ctrl+t themes")
}

func (m model) viewSaveImages() string {
	var help = "enter save · ctrl+t themes · esc cancel"
	var subtitle = "Save the current selection, including added and deselected images"
	if m.state == stateSavingImages {
		subtitle = "Saving reviewed images…"
		help = "ctrl+c quit"
	}
	return m.screen("Save reviewed images", subtitle, m.saveInput.View(), help)
}

// viewDownloading renders the download progress screen: an aggregate bar
// for completed images, plus a per-image mini bar for each in-flight pull
// so the user can see all concurrent downloads advancing.
func (m model) viewDownloading() string {
	percent := 0.0
	if m.downTotal > 0 {
		percent = float64(m.downCurrent) / float64(m.downTotal)
	}
	title := fmt.Sprintf("Downloading images · %s %s", m.selectedPkg.Name, m.selectedVersion)
	const help = "esc cancel · ctrl+c quit"

	count := fmt.Sprintf("  %d/%d", m.downCurrent, m.downTotal)
	bar := m.progress
	bar.SetWidth(max(10, m.contentWidth()-lipgloss.Width(count)))
	lines := []string{bar.ViewAs(percent) + m.styles.primary.Render(count), ""}

	// Sort refs for stable display (map iteration order is random).
	refs := make([]string, 0, len(m.imageProgress))
	for ref := range m.imageProgress {
		refs = append(refs, ref)
	}
	sort.Strings(refs)
	// Two rows per image: the reference, then its bar and byte count.
	room := max(1, (m.bodyHeight(title, "", help)-len(lines)-1)/2)
	for i, ref := range refs {
		if i == room && len(refs) > room {
			lines = append(lines, m.styles.faint.Render(fmt.Sprintf("+ %d more in progress", len(refs)-room)))
			break
		}
		p := m.imageProgress[ref]
		lines = append(lines,
			m.styles.primary.Render(truncateMiddle(ref, m.contentWidth())),
			fmt.Sprintf("%s %s", m.miniBar(p.written, p.total, max(8, min(30, m.contentWidth()-26))), m.byteLabel(p.written, p.total)))
	}
	if len(refs) == 0 {
		lines = append(lines, m.styles.muted.Render(m.spinner.View()+" waiting for first bytes…"))
	}
	if len(m.failures) > 0 {
		lines = append(lines, m.styles.errorMsg.Render(fmt.Sprintf("%d failed so far", len(m.failures))))
	}
	return m.screen(title, "", strings.Join(lines, "\n"), help)
}

// miniBar renders a width-cell ASCII progress bar for (written/total).
// When total is 0 or unknown, it renders an indeterminate spinner-ish bar.
func (m model) miniBar(written, total int64, width int) string {
	if total <= 0 {
		// Indeterminate: fill proportionally to written but cap at width,
		// so the user sees motion without a false percentage.
		fill := min(int(written/(1024*1024)), width) // 1 cell per MiB written
		return m.bar(fill, width)
	}
	if written > total {
		written = total
	}
	fill := min(int(float64(width)*float64(written)/float64(total)), width)
	return m.bar(fill, width)
}

// bar renders a width-cell progress bar with a gold fill on a faint track,
// bracketed in the faint tone so the bar recedes until it fills.
func (m model) bar(fill, width int) string {
	bracket := m.styles.faint
	filled := m.styles.selected.Render(strings.Repeat("━", fill))
	track := m.styles.faint.Render(strings.Repeat("─", width-fill))
	return bracket.Render("[") + filled + track + bracket.Render("]")
}

// byteLabel renders "written / total" (human-readable) or just "written"
// when total is unknown.
func (m model) byteLabel(written, total int64) string {
	if total > 0 {
		return m.styles.muted.Render(fmt.Sprintf("%s / %s", humanBytes(written), humanBytes(total)))
	}
	return m.styles.muted.Render(humanBytes(written))
}

// viewBundling renders the brief archive-assembly step.
// Bundle ignores ctx, so Esc is a no-op; only ctrl+c aborts the whole process.
func (m model) viewBundling() string {
	body := lipgloss.JoinVertical(lipgloss.Left,
		m.spinnerLine("Assembling bundle…"),
		m.styles.muted.Render("esc is disabled while the archive is written"),
	)
	return m.screen("", "", body, "ctrl+c quit")
}

// failureBlock renders one failed image: its reference and the reason, on at
// most three rows.
func (m model) failureBlock(f pipeline.ImageFailure) []string {
	width := m.contentWidth()
	rows := []string{m.styles.selected.Render(truncateMiddle(f.Ref, width))}
	reason := strings.Split(ansi.Wrap(failureReason(f), width-2, " /"), "\n")
	if len(reason) > 2 {
		reason = []string{reason[0], truncateMiddle(strings.Join(reason[1:], " "), width-2)}
	}
	for _, line := range reason {
		rows = append(rows, m.styles.muted.Render("  "+line))
	}
	return rows
}

// failureReason drops the noise around a pull error: the reference is already
// shown above it, and a cancelled pull needs no transport detail.
func failureReason(f pipeline.ImageFailure) string {
	if errors.Is(f.Err, context.Canceled) {
		return "cancelled before completion"
	}
	reason := errLine(f.Err)
	for _, verb := range []string{"save ", "pull "} {
		reason = strings.TrimPrefix(reason, verb+f.Ref+": ")
	}
	return reason
}

// viewDownloadReview lists the images that failed to download and the reasons,
// letting the user retry, continue, or abort.
func (m model) viewDownloadReview() string {
	title := fmt.Sprintf("%d image(s) failed to download", len(m.failures))
	subtitle := fmt.Sprintf("%d downloaded successfully", len(m.entries))
	help := "r retry failed · j/k scroll · esc back to images · q quit"
	if len(m.entries) > 0 {
		help = fmt.Sprintf("r retry failed · c continue with %d · j/k scroll · esc back to images · q quit", len(m.entries))
	}
	height := m.bodyHeight(title, subtitle, help)
	var rows []string
	start := min(m.failureOffset, max(0, len(m.failures)-1))
	if start > 0 {
		rows = append(rows, m.styles.faint.Render(fmt.Sprintf("↑ %d more", start)))
	}
	for i := start; i < len(m.failures); i++ {
		block := m.failureBlock(m.failures[i])
		// Keep one row for the "more" marker, but always show one failure.
		if i > start && len(rows)+len(block) > height-1 {
			rows = append(rows, m.styles.faint.Render(fmt.Sprintf("↓ %d more", len(m.failures)-i)))
			break
		}
		rows = append(rows, block...)
	}
	return m.screen(title, subtitle, strings.Join(rows, "\n"), help)
}

// humanBytes formats a byte count with a binary unit suffix, e.g. 1536 -> "1.5 KiB".
func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

// errLine renders an error as a single trimmed line for compact display.
func errLine(err error) string {
	if err == nil {
		return ""
	}
	return strings.ReplaceAll(err.Error(), "\n", " ")
}

// viewDone renders the success summary with image counts and next-step hints.
func (m model) viewDone() string {
	const help = "a add another chart · n new session · q quit · ctrl+t themes"
	width := m.contentWidth()
	summary := fmt.Sprintf("%d images", len(m.entries))
	// A chart-only bundle (e.g. a CRD chart) ships no images, so load.sh has
	// nothing to push — say so and point at the chart instead of load.sh.
	chartOnly := len(m.entries) == 0 && len(m.failures) == 0
	style := m.styles.muted
	switch {
	case chartOnly:
		summary = "chart only · no images (CRDs/manifests in the chart)"
	case len(m.failures) > 0:
		summary = fmt.Sprintf("%d images · %d failed (skipped)", len(m.entries), len(m.failures))
		style = m.styles.errorMsg
	}
	if size := bundleSizeHint(m.bundlePath); size != "" {
		summary += " · " + size
	}
	// On narrow terminals the directory moves to a cd line, so the name and the
	// commands stay whole.
	path, dir := m.bundlePath, ""
	if len("helmdownloader verify ")+len(shellArg(path))+2 > width && filepath.Dir(path) != "." {
		dir, path = filepath.Dir(path), filepath.Base(path)
	}
	lines := []string{m.styles.primary.Render(path), style.Render(summary)}
	if skipped := len(m.prepared.SkippedDocuments); skipped > 0 {
		lines = append(lines, m.styles.errorMsg.Render(skippedDocumentsWarning(skipped)+" (listed in HOWTO.txt)"))
	}

	var next []string
	if dir != "" {
		next = append(next, "cd "+shellArg(dir))
	}
	next = append(next, "helmdownloader verify "+shellArg(path))
	if chartOnly {
		next = append(next, bundleExtractCmd(path)+"   # extract the chart, then helm install")
	} else {
		next = append(next, bundleExtractCmd(path)+" && ./load.sh")
	}
	if !m.compact() {
		lines = append(lines, "")
	}
	lines = append(lines, m.styles.muted.Render("Next:"))
	for _, cmd := range next {
		lines = append(lines, m.styles.primary.Render("  "+cmd))
	}
	// When the user chained charts this session, list every bundle produced so
	// far — each chart ships its own archive.
	if len(m.sessionBundles) > 1 {
		lines = append(lines, "",
			m.styles.muted.Render(fmt.Sprintf("Session bundles (%d):", len(m.sessionBundles))))
		for _, recorded := range m.sessionBundles {
			lines = append(lines, m.styles.muted.Render("  "+truncateMiddle(recorded.path, width-2)))
		}
	}
	return m.screen("✓ Bundle created", "", strings.Join(lines, "\n"), help)
}

// skippedDocumentsWarning tells the user that discovery could not read part of
// the chart, so the image list may be incomplete.
func skippedDocumentsWarning(count int) string {
	return fmt.Sprintf("⚠ %d unreadable YAML document(s): images may be missing", count)
}

// bundleExtractCmd returns a tar extract command matching the bundle codec
// (gzip .tar.gz vs zstd .tar.zst).
func bundleExtractCmd(path string) string {
	if strings.HasSuffix(path, ".tar.zst") {
		return fmt.Sprintf("tar --zstd -xf %s", shellArg(path))
	}
	return fmt.Sprintf("tar xzf %s", shellArg(path))
}

// shellArg quotes a path for safe copy-paste into a shell, but only when it
// contains characters that would otherwise split or expand. Clean paths stay
// bare so the common case reads cleanly. Single-quote wrapping prevents any
// expansion; an embedded single quote is escaped the POSIX way ('\”).
func shellArg(path string) string {
	if path == "" || !strings.ContainsAny(path, " \t\n\"'\\$`*?[]|&;<>(){}#~!") {
		return path
	}
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

// bundleSizeHint returns a human-readable size for path, or empty if unavailable.
func bundleSizeHint(path string) string {
	if path == "" {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return humanBytes(info.Size())
}

// viewError renders the error screen with an optional step label.
func (m model) viewError() string {
	title := "Error"
	if m.errStep != "" {
		title = fmt.Sprintf("Error · %s", m.errStep)
	}
	help := "n new session · q quit · ctrl+t themes"
	if _, ok := errorReturnState(m.errStep, m.selectedPkg.Name != ""); ok {
		help = "esc back · n new session · q quit · ctrl+t themes"
	}
	message := ""
	if m.err != nil {
		message = m.err.Error()
	}
	// Keep the start (what failed) and the end (why) of long tool output.
	lines := strings.Split(ansi.Wrap(message, m.contentWidth(), " /&"), "\n")
	if h := m.bodyHeight(title, "", help); len(lines) > h && h >= 3 {
		head := (h - 1) / 2
		tail := h - 1 - head
		lines = append(append(lines[:head:head], "…"), lines[len(lines)-tail:]...)
	}
	return m.screen(title, "", m.styles.primary.Render(strings.Join(lines, "\n")), help)
}

// viewThemeMenu renders the theme picker. Moving the cursor live-previews the
// palette; Enter keeps it, Esc restores the previous theme.
func (m model) viewThemeMenu() string {
	const help = "enter apply · esc cancel · j/k move · 1-6 jump"
	var rows []string
	for i, name := range themeMenuEntries() {
		marker := "  "
		line := fmt.Sprintf("%d  %s", i+1, name.label)
		if name.id == m.themeBeforeMenu {
			line += "  (was)"
		}
		switch {
		case i == m.themeMenuCursor:
			rows = append(rows, m.styles.hover.Render("▸ "+line))
		case name.id == config.NormalizeTheme(m.cfg.Theme):
			rows = append(rows, m.styles.selected.Render(marker+line))
		default:
			rows = append(rows, m.styles.primary.Render(marker+line))
		}
	}
	subtitle := "choose a palette (live preview)"
	// Keep the cursor row visible on short terminals.
	if h := m.bodyHeight("Theme", subtitle, help) - 2; len(rows) > h+2 {
		h = max(1, h+2)
		start := max(0, min(m.themeMenuCursor-h/2, len(rows)-h))
		rows = rows[start : start+h]
	}
	rows = append(rows, "", m.styles.muted.Render("preview: "+config.NormalizeTheme(m.cfg.Theme)))
	return m.screen("Theme", subtitle, strings.Join(rows, "\n"), help)
}

// themeMenuEntry is one row in the theme picker.
type themeMenuEntry struct {
	id    string
	label string
}

// themeMenuEntries returns display labels for config.ThemeMenu in order.
func themeMenuEntries() []themeMenuEntry {
	labels := map[string]string{
		config.ThemeAuto:         "auto — follow terminal",
		config.ThemeLight:        "light — cream & bronze",
		config.ThemeDark:         "dark — slate & gold",
		config.ThemeHighContrast: "high-contrast — black & white",
		config.ThemeOcean:        "ocean — cool blue & cyan",
		config.ThemeMatrix:       "matrix — green on black",
	}
	out := make([]themeMenuEntry, 0, len(config.ThemeMenu))
	for _, id := range config.ThemeMenu {
		label := labels[id]
		if label == "" {
			label = id
		}
		out = append(out, themeMenuEntry{id: id, label: label})
	}
	return out
}
