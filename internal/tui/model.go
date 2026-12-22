// Package tui implements the terminal user interface for helmdownloader.
package tui

import (
	"context"

	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/progress"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/julienhmmt/helmdownloader/pkg/artifacthub"
	"github.com/julienhmmt/helmdownloader/pkg/bundle"
	"github.com/julienhmmt/helmdownloader/pkg/config"
	"github.com/julienhmmt/helmdownloader/pkg/images"
	"github.com/julienhmmt/helmdownloader/pkg/log"
	"github.com/julienhmmt/helmdownloader/pkg/pipeline"
)

// state enumerates the screens of the application.
type state int

const (
	stateSearch state = iota
	stateSearching
	stateResults
	stateFilterInput
	stateVersions
	statePreparing
	stateReview
	stateAddImage
	stateSaveImages
	stateSavingImages
	stateDownloading
	stateDownloadReview
	stateBundling
	stateDone
	stateError
	stateThemeMenu
)

// imageProgress is the byte-level progress of one in-flight image pull.
type imageProgress struct {
	written int64
	total   int64
}

type sessionBundle struct {
	path     string
	included int
	missing  int
	skipped  int // unreadable YAML documents, whose images are unknown
}

// model is the root Bubble Tea model holding all UI and domain state.
type model struct {
	cfg      config.Config
	client   *artifacthub.Client
	pipeline *pipeline.Pipeline
	styles   styleSet
	logger   *log.Logger

	// ctx is cancelled on any quit/reset path so in-flight helm and registry
	// operations abort instead of running to completion after the user leaves.
	// cancel is the matching cancel func; it is safe to call more than once.
	ctx    context.Context
	cancel context.CancelFunc

	// reqSeq tags the current search/versions/prepare request. Results carrying
	// an older seq belong to a cancelled or superseded request and are dropped.
	reqSeq uint64

	// bgIsDark is the effective palette darkness (from the active theme).
	bgIsDark bool
	// detectedIsDark is the terminal background darkness from
	// BackgroundColorMsg. Only auto uses this; named themes ignore it. Defaults
	// to true (dark-friendly) until detection arrives.
	detectedIsDark bool
	// bgKnown is true once a named theme is active, or auto detection has
	// answered (or the user forced a preview). Used to avoid thrashing styles.
	bgKnown bool

	state             state
	width             int
	height            int
	spinner           spinner.Model
	progress          progress.Model
	search            textinput.Model
	addInput          textinput.Model
	saveInput         textinput.Model
	saveOverwritePath string
	filter            textinput.Model
	results           list.Model
	versions          list.Model

	// allPackages holds the raw search results; the results list shows the
	// sort/filter projection of this slice. Keeping the raw set lets the user
	// change sort/filter without re-querying ArtifactHub.
	allPackages []artifacthub.Package
	sortField   sortField
	sortDir     sortDir
	filterField filterField
	filterValue string // substring typed in the filter input

	selectedPkg     artifacthub.Package
	selectedVersion string
	prepared        pipeline.Prepared
	reviewImages    []images.Image
	reviewCursor    int
	reviewOffset    int // first visible index in reviewImages (windowed list)

	activity    chan tea.Msg
	downCurrent int
	downTotal   int
	// imageProgress tracks byte-level progress per in-flight image ref,
	// so the download screen can show all concurrent pulls advancing
	// rather than flapping between refs.
	imageProgress map[string]imageProgress
	// cancelArmed tracks the double-esc gate on the download screen: the
	// first esc arms cancellation, the second actually cancels.
	cancelArmed bool
	// cancelling is set after the second esc on the download screen: the
	// context is cancelled and the UI waits for the download goroutine's
	// final message so completed images are kept.
	cancelling bool
	// failureOffset scrolls the failed-images list.
	failureOffset int
	entries       []bundle.ImageEntry
	failures      []pipeline.ImageFailure
	bundlePath    string
	// sessionBundles accumulates every bundle path created this session. The user
	// can chain charts ("add another chart" on the done screen); each chart still
	// produces its own bundle, and the done screen lists them all.
	sessionBundles []sessionBundle
	err            error
	// errStep labels which async step failed (search, prepare, download, bundle)
	// so the error screen can frame the message for the user.
	errStep string
	// status is a short, ephemeral line shown under the body (not an error
	// state). Cleared on most navigation. Prefer status over stateError for
	// recoverable UX (empty results, silent no-ops, soft validation).
	status string
	// statusWarn selects warning styling for status: true renders it in the
	// error tone (setWarning), false in the muted info tone (setStatus).
	statusWarn bool
	// reviewWarnAck tracks whether the user already acknowledged a progressive
	// safety warning on the review screen (deprecated chart / prerelease).
	reviewWarnAck bool

	// Theme menu (Ctrl+T). themeMenuReturn is the screen to restore on
	// confirm/cancel; themeBeforeMenu is the theme restored if the user Escs
	// after live-previewing other palettes.
	themeMenuCursor int
	themeMenuReturn state
	themeBeforeMenu string
}

// setStatus stores a soft informational status message for the next render.
func (m *model) setStatus(s string) {
	m.status = s
	m.statusWarn = false
}

// setWarning stores a status message rendered in the warning (error) tone.
func (m *model) setWarning(s string) {
	m.status = s
	m.statusWarn = true
}

// clearStatus clears any soft status message.
func (m *model) clearStatus() {
	m.status = ""
	m.statusWarn = false
}

// statusStyle returns the style for the current status message: warning tone
// when set via setWarning, otherwise the quieter info tone.
func (m model) statusStyle() lipgloss.Style {
	if m.statusWarn {
		return m.styles.errorMsg
	}
	return m.styles.subtitle
}

// newModel constructs the root model from cfg.
func newModel(cfg config.Config, logger *log.Logger) model {
	theme := config.NormalizeTheme(cfg.Theme)
	// Auto starts dark-friendly until BackgroundColorMsg arrives.
	detectedIsDark := true
	forced := config.ThemeIsForced(theme)
	styles := newStyles(theme, detectedIsDark)
	bgIsDark := styles.palette.isDark

	spin := spinner.New()
	spin.Spinner = spinner.Dot
	spin.Style = lipgloss.NewStyle().Foreground(styles.palette.accent)

	fill, empty := progressColors(styles.palette)
	prog := progress.New(
		progress.WithColors(fill, empty),
		progress.WithWidth(60),
		progress.WithFillCharacters('━', '─'),
	)
	prog.EmptyColor = empty

	search := textinput.New()
	search.Placeholder = "search charts (e.g. argo-cd, mattermost)…"
	search.SetStyles(textInputStyles(styles.palette))
	search.Focus()
	search.CharLimit = 100

	add := textinput.New()
	add.Placeholder = "registry/repo:tag"
	add.SetStyles(textInputStyles(styles.palette))
	add.CharLimit = 200

	var save = textinput.New()
	save.Placeholder = "reviewed-images.json"
	save.SetStyles(textInputStyles(styles.palette))
	filter := textinput.New()
	filter.Placeholder = "substring (e.g. bitnami, argo)…"
	filter.SetStyles(textInputStyles(styles.palette))
	filter.CharLimit = 100

	resultsList := list.New(nil, newHoverDelegate(styles.palette), 0, 0)
	configureList(&resultsList)

	versionsList := list.New(nil, newHoverDelegate(styles.palette), 0, 0)
	configureList(&versionsList)

	ctx, cancel := context.WithCancel(context.Background())

	client, clientErr := artifacthub.New(cfg.ArtifactHubURL, cfg.HTTPSProxy, logger)
	m := model{
		cfg:            cfg,
		client:         client,
		pipeline:       pipeline.New(cfg, logger),
		styles:         styles,
		logger:         logger,
		ctx:            ctx,
		cancel:         cancel,
		bgIsDark:       bgIsDark,
		detectedIsDark: detectedIsDark,
		bgKnown:        forced,
		state:          stateSearch,
		spinner:        spin,
		progress:       prog,
		search:         search,
		addInput:       add,
		saveInput:      save,
		filter:         filter,
		results:        resultsList,
		versions:       versionsList,
		activity:       make(chan tea.Msg, 16),
		imageProgress:  map[string]imageProgress{},
		sortField:      sortStars,
		sortDir:        sortDesc,
	}
	if clientErr != nil {
		m.state = stateError
		m.err = clientErr
	}
	return m
}

// configureList strips the list chrome the app layout already provides. Quit
// keys are disabled so q/esc never leave the program behind the app's back.
func configureList(l *list.Model) {
	l.SetShowTitle(false)
	l.SetShowStatusBar(false)
	l.SetShowHelp(false)
	l.DisableQuitKeybindings()
}

// sizeLists fits both lists and the text inputs to the current layout.
func (m *model) sizeLists() {
	if m.width <= 0 || m.height <= 0 {
		return
	}
	width := m.contentWidth()
	// The filter box takes rows of its own: show it only while typing.
	m.results.SetShowFilter(m.results.FilterState() == list.Filtering)
	m.versions.SetShowFilter(m.versions.FilterState() == list.Filtering)
	m.results.SetSize(width, m.bodyHeight("Choose a chart", m.resultsSubtitle(), resultsHelp))
	m.versions.SetSize(width, m.bodyHeight("Choose a version", m.selectedPkg.Name, versionsHelp))
	// Prompt ("> ") and cursor take three cells.
	m.search.SetWidth(width - 3)
	m.addInput.SetWidth(width - 3)
	m.saveInput.SetWidth(width - 3)
	m.filter.SetWidth(width - 3)
}

// applyTheme rebuilds styles and list/spinner chrome from the active cfg.Theme.
// Auto always follows m.detectedIsDark (terminal), never the last named theme.
func (m *model) applyTheme() {
	m.styles = newStyles(m.cfg.Theme, m.detectedIsDark)
	m.bgIsDark = m.styles.palette.isDark
	if config.ThemeIsForced(m.cfg.Theme) {
		m.bgKnown = true
	}
	m.spinner.Style = lipgloss.NewStyle().Foreground(m.styles.palette.accent)
	fill, empty := progressColors(m.styles.palette)
	m.progress.FullColor = fill
	m.progress.EmptyColor = empty
	m.results.SetDelegate(newHoverDelegate(m.styles.palette))
	m.versions.SetDelegate(newHoverDelegate(m.styles.palette))
	// Text inputs keep dark-default ANSI styles unless re-themed — fix that so
	// light mode does not show a white prompt/placeholder on cream.
	inputStyles := textInputStyles(m.styles.palette)
	m.search.SetStyles(inputStyles)
	m.addInput.SetStyles(inputStyles)
	m.saveInput.SetStyles(inputStyles)
	m.filter.SetStyles(inputStyles)
	// Re-stamp package item palettes so list meta colors match.
	if len(m.allPackages) > 0 {
		m.refreshResults()
	}
}

// openThemeMenu switches to the theme picker, remembering the prior screen and
// theme so Esc can cancel a live preview.
func (m *model) openThemeMenu() {
	m.themeMenuReturn = m.state
	m.themeBeforeMenu = config.NormalizeTheme(m.cfg.Theme)
	m.themeMenuCursor = config.ThemeMenuIndex(m.cfg.Theme)
	m.clearStatus()
	m.state = stateThemeMenu
}

// previewThemeAtCursor applies the palette under the menu cursor without leaving
// the menu, so the user can see each theme before confirming.
func (m *model) previewThemeAtCursor() {
	if m.themeMenuCursor < 0 || m.themeMenuCursor >= len(config.ThemeMenu) {
		return
	}
	m.cfg.Theme = config.ThemeMenu[m.themeMenuCursor]
	m.applyTheme()
}

// confirmThemeMenu keeps the currently previewed theme and returns to the prior
// screen. Selecting auto re-requests terminal background detection.
func (m *model) confirmThemeMenu() tea.Cmd {
	m.clearStatus()
	m.setStatus("Theme: " + config.NormalizeTheme(m.cfg.Theme))
	m.state = m.themeMenuReturn
	if config.NormalizeTheme(m.cfg.Theme) == config.ThemeAuto {
		m.bgKnown = false
		return tea.RequestBackgroundColor
	}
	return nil
}

// cancelThemeMenu restores the theme active when the menu opened and returns.
// Restoring auto re-requests terminal background detection.
func (m *model) cancelThemeMenu() tea.Cmd {
	m.cfg.Theme = m.themeBeforeMenu
	m.applyTheme()
	m.clearStatus()
	m.state = m.themeMenuReturn
	if config.NormalizeTheme(m.cfg.Theme) == config.ThemeAuto {
		m.bgKnown = false
		return tea.RequestBackgroundColor
	}
	return nil
}

// Init starts the spinner and, for theme=auto, requests the terminal background.
func (m model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.spinner.Tick}
	if config.NormalizeTheme(m.cfg.Theme) == config.ThemeAuto {
		cmds = append(cmds, tea.RequestBackgroundColor)
	}
	return tea.Batch(cmds...)
}
