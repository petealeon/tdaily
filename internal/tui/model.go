// Package tui implements the single-screen Bubble Tea reader.
package tui

import (
	"errors"
	"os/exec"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/petealeon/tdaily/internal/audio"
	"github.com/petealeon/tdaily/internal/data"
	"github.com/petealeon/tdaily/internal/podcast"
	"github.com/petealeon/tdaily/internal/usccb"
)

const (
	railWidth    = 8
	chromeHeight = 5 // header, tabs, divider, transport, status

	offlineStatus = "offline — internet unavailable; showing cached readings · r to retry"
)

type tickMsg time.Time

type audioStatusMsg struct {
	status audio.Status
}

type refreshedMsg struct {
	readings *usccb.Feed
	episodes *podcast.Feed
	err      error
}

// dayLoadedMsg carries the result of loading one day or one Mass variant.
// variant is -1 for a whole day fetch, or the variant index for a Mass page.
type dayLoadedMsg struct {
	key     string
	variant int
	day     *usccb.Day
	err     error
}

// Model is the whole TUI: date rail, reading tabs, viewport, transport, help.
type Model struct {
	readings *usccb.Feed
	episodes *podcast.Feed
	audio    *audio.Controller

	vp         viewport.Model
	dateIdx    int
	tabIdx     int
	variantIdx int

	width      int
	height     int
	help       bool
	helpScroll int
	status     string

	loadingKey     string
	loadingVariant int
	pending        tea.Cmd

	audioStatus audio.Status
	audioKey    string
}

// New builds a model. The date is only a preference: if it is absent, today
// is used when present, otherwise the newest date in the feed.
func New(readings *usccb.Feed, episodes *podcast.Feed, date string) Model {
	m := Model{
		readings: readings,
		episodes: episodes,
		audio:    audio.New(),
		vp:       viewport.New(80, 20),
	}
	m.audioStatus = m.audio.Status()
	if readings == nil || len(readings.Order) == 0 {
		m.status = "no readings in the feed"
		return m
	}
	m.dateIdx = initialDateIndex(readings, date)
	m.variantIdx = defaultVariant(m.currentDay())
	if data.Stale(readings, episodes) {
		m.status = "cache is stale; press r to refresh"
	}
	m.pending = m.requestLoad()
	m.syncViewport()
	return m
}

// SetError replaces the status line with a user-facing load failure. When the
// network is unreachable it explains that cached readings are still being used.
func (m *Model) SetError(err error) {
	switch {
	case err == nil:
	case errors.Is(err, data.ErrOffline):
		m.status = offlineStatus
	default:
		m.status = "offline: " + shortError(err)
	}
}

// Init starts the quiet audio poll and loads the opening day if it is missing.
func (m Model) Init() tea.Cmd {
	if m.pending == nil {
		return tickCmd()
	}
	return tea.Batch(tickCmd(), m.pending)
}

// Update handles window size, feed refresh, audio status, keys, and scrolling.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.layout()
		return m, nil

	case tickMsg:
		return m, tea.Batch(tickCmd(), pollAudioCmd(m.audio))

	case audioStatusMsg:
		m.audioStatus = msg.status
		return m, nil

	case dayLoadedMsg:
		m.handleDayLoaded(msg)
		if msg.err != nil {
			return m, nil
		}
		return m, m.requestLoad()

	case refreshedMsg:
		key := m.selectedKey()
		if msg.readings != nil {
			m.readings = msg.readings
		}
		if msg.episodes != nil {
			m.episodes = msg.episodes
		}
		m.restoreKey(key)
		switch {
		case msg.err == nil:
			m.status = "feeds refreshed"
		case errors.Is(msg.err, data.ErrOffline):
			m.status = offlineStatus
		default:
			m.status = "refresh: " + shortError(msg.err)
		}
		m.syncViewport()
		return m, m.requestLoad()

	case tea.KeyMsg:
		if handled, cmd := m.applyKey(msg); handled {
			return m, cmd
		}

	default:
		// fall through to the viewport
	}

	var cmd tea.Cmd
	m.vp, cmd = m.vp.Update(msg)
	return m, cmd
}

// View renders the full screen. The help view replaces the reader view.
func (m Model) View() string {
	if m.width <= 0 || m.height <= 0 {
		return "Loading…"
	}
	if m.help {
		return fitHeight(m.renderHelp(), m.height)
	}
	return fitHeight(m.renderMain(), m.height)
}

func (m *Model) applyKey(msg tea.KeyMsg) (bool, tea.Cmd) {
	if m.help {
		page := m.helpPageSize()
		switch msg.String() {
		case "?", "q", "esc", "ctrl+c":
			m.help = false
			m.helpScroll = 0
		case "up", "k":
			m.helpScroll--
			m.clampHelpScroll()
		case "down", "j":
			m.helpScroll++
			m.clampHelpScroll()
		case "pgup", "ctrl+u":
			m.helpScroll -= page
			m.clampHelpScroll()
		case "pgdown", "ctrl+d", " ":
			m.helpScroll += page
			m.clampHelpScroll()
		case "g", "home":
			m.helpScroll = 0
		case "G", "end":
			m.helpScroll = len(m.helpLines())
			m.clampHelpScroll()
		}
		return true, nil
	}

	switch msg.Type {
	case tea.KeyUp:
		m.moveDate(-1)
		return true, m.requestLoad()
	case tea.KeyDown:
		m.moveDate(1)
		return true, m.requestLoad()
	case tea.KeyLeft:
		return true, m.seek(-10)
	case tea.KeyRight:
		return true, m.seek(10)
	case tea.KeyTab:
		m.moveTab(1)
		return true, nil
	case tea.KeyShiftTab:
		m.moveTab(-1)
		return true, nil
	case tea.KeyCtrlC:
		m.audio.Close()
		return true, tea.Quit
	}

	switch msg.String() {
	case "j":
		m.moveDate(1)
		return true, m.requestLoad()
	case "k":
		m.moveDate(-1)
		return true, m.requestLoad()
	case "g":
		if m.readings != nil {
			m.selectDate(0)
		}
		return true, m.requestLoad()
	case "G":
		if m.readings != nil {
			m.selectDate(len(m.readings.Order) - 1)
		}
		return true, m.requestLoad()
	case "t":
		m.goToday()
		return true, m.requestLoad()
	case "[":
		m.moveVariant(-1)
		return true, m.requestLoad()
	case "]":
		m.moveVariant(1)
		return true, m.requestLoad()
	case " ":
		if err := m.toggleAudio(); err != nil {
			m.status = shortError(err)
		}
	case "y":
		m.copyCurrent()
	case "r":
		m.status = "refreshing feeds…"
		return true, refreshCmd()
	case "?":
		m.help = true
	case "q":
		m.audio.Close()
		return true, tea.Quit
	default:
		return false, nil
	}
	return true, nil
}

func (m *Model) seek(seconds float64) tea.Cmd {
	err := m.audio.Seek(seconds)
	switch {
	case err == nil:
		m.status = ""
	case errors.Is(err, audio.ErrEnded):
		m.status = "podcast finished — press space to replay"
	case errors.Is(err, audio.ErrNotPlaying):
		m.status = "nothing is playing"
	default:
		m.status = shortError(err)
	}
	return pollAudioCmd(m.audio)
}

func (m *Model) toggleAudio() error {
	ep := m.episodeForCurrent()
	if ep == nil {
		m.status = "no podcast episode for " + displayDate(m.selectedKey())
		return nil
	}

	key := m.selectedKey()
	if err := m.audio.Toggle(ep.URL); err != nil {
		return err
	}
	m.audioKey = key
	m.audioStatus = m.audio.Status()
	m.status = ""
	return nil
}

func (m *Model) copyCurrent() {
	tabs := m.currentTabs()
	if len(tabs) == 0 {
		m.status = "nothing to copy"
		return
	}
	text := tabs[m.tabIdx].Plain()
	candidates := []struct {
		name string
		args []string
	}{
		{"wl-copy", nil},
		{"xclip", []string{"-selection", "clipboard"}},
		{"pbcopy", nil},
	}
	for _, candidate := range candidates {
		if _, err := exec.LookPath(candidate.name); err != nil {
			continue
		}
		cmd := exec.Command(candidate.name, candidate.args...)
		cmd.Stdin = strings.NewReader(text)
		if err := cmd.Run(); err != nil {
			m.status = "copy failed: " + shortError(err)
			return
		}
		m.status = "copied " + tabs[m.tabIdx].Label
		return
	}
	m.status = "no clipboard tool (wl-copy, xclip, or pbcopy)"
}

func (m *Model) moveDate(delta int) {
	if m.readings == nil || len(m.readings.Order) == 0 {
		return
	}
	m.selectDate(m.dateIdx + delta)
}

func (m *Model) selectDate(index int) {
	if m.readings == nil || len(m.readings.Order) == 0 {
		return
	}
	if index < 0 {
		index = 0
	}
	if index >= len(m.readings.Order) {
		index = len(m.readings.Order) - 1
	}
	if index == m.dateIdx {
		return
	}
	m.dateIdx = index
	m.tabIdx = 0
	m.variantIdx = defaultVariant(m.currentDay())
	m.syncViewport()
}

func (m *Model) moveVariant(delta int) {
	day := m.currentDay()
	if day == nil || len(day.Variants) == 0 {
		return
	}
	n := len(day.Variants)
	m.variantIdx = (m.variantIndex() + delta + n) % n
	m.tabIdx = 0
	m.syncViewport()
}

func (m *Model) moveTab(delta int) {
	tabs := m.currentTabs()
	if len(tabs) == 0 {
		return
	}
	m.tabIdx = (m.tabIdx + delta + len(tabs)) % len(tabs)
	m.syncViewport()
}

func (m *Model) goToday() {
	today := time.Now().Format("2006-01-02")
	if index := indexForKey(m.readings, today); index >= 0 {
		m.selectDate(index)
		return
	}
	if m.readings == nil || len(m.readings.Order) == 0 {
		m.status = "no readings in the feed"
		return
	}
	latest := 0
	for i, key := range m.readings.Order {
		if key <= today {
			latest = i
		}
	}
	m.selectDate(latest)
	m.status = "today (" + displayDate(today) + ") is not in the feed; showing " + displayDate(m.readings.Order[latest])
}

func (m Model) chromeHeight() int {
	if day := m.currentDay(); day != nil && len(day.Variants) > 0 {
		return chromeHeight + 1
	}
	return chromeHeight
}

func (m *Model) layout() {
	width := m.width - railWidth - 1
	if width < 10 {
		width = 10
	}
	height := m.height - m.chromeHeight()
	if height < 1 {
		height = 1
	}
	m.vp.Width = width
	m.vp.Height = height
	m.syncViewport()
}

func (m *Model) syncViewport() {
	m.clampSelection()
	if m.readings == nil || len(m.readings.Order) == 0 {
		m.vp.SetContent(mutedStyle.Render("No readings in the feed."))
		return
	}
	if !m.activeDayReady() {
		key := m.selectedKey()
		if m.loadingKey == key && m.loadingVariant == m.loadVariantIndex() {
			m.vp.SetContent(mutedStyle.Render("Loading readings for " + displayDate(key) + "…"))
		} else {
			m.vp.SetContent(mutedStyle.Render("Readings for " + displayDate(key) + " are not loaded. Check the connection, then select this date again."))
		}
		m.vp.GotoTop()
		return
	}
	tabs := m.currentTabs()
	if len(tabs) == 0 {
		m.vp.SetContent(mutedStyle.Render("No sections in this day's feed."))
		return
	}
	m.vp.SetContent(renderTab(tabs[m.tabIdx], m.vp.Width))
	m.vp.GotoTop()
}

func (m *Model) clampSelection() {
	if m.readings == nil || len(m.readings.Order) == 0 {
		m.dateIdx = 0
		m.tabIdx = 0
		m.variantIdx = 0
		return
	}
	if m.dateIdx < 0 {
		m.dateIdx = 0
	}
	if m.dateIdx >= len(m.readings.Order) {
		m.dateIdx = len(m.readings.Order) - 1
	}
	if day := m.currentDay(); day != nil && len(day.Variants) > 0 {
		if m.variantIdx < 0 {
			m.variantIdx = 0
		} else if m.variantIdx >= len(day.Variants) {
			m.variantIdx = len(day.Variants) - 1
		}
	} else {
		m.variantIdx = 0
	}
	tabs := m.currentTabs()
	if len(tabs) == 0 {
		m.tabIdx = 0
	} else if m.tabIdx >= len(tabs) {
		m.tabIdx = len(tabs) - 1
	} else if m.tabIdx < 0 {
		m.tabIdx = 0
	}
}

func (m *Model) restoreKey(key string) {
	index := indexForKey(m.readings, key)
	if index >= 0 {
		m.dateIdx = index
	}
	m.clampSelection()
}

// requestLoad starts a background fetch when the selected date or Mass variant
// has no readings yet. It returns nil when nothing needs loading.
func (m *Model) requestLoad() tea.Cmd {
	day := m.currentDay()
	key := m.selectedKey()
	if day == nil || key == "" || m.activeDayReady() {
		return nil
	}
	variant := m.loadVariantIndex()
	if m.loadingKey == key && m.loadingVariant == variant {
		return nil
	}
	m.loadingKey = key
	m.loadingVariant = variant
	m.status = "loading " + displayDate(key) + "…"
	m.syncViewport()
	if len(day.Variants) > 0 {
		return loadVariantCmd(key, variant, day.Variants[variant].URL)
	}
	return loadDayCmd(key)
}

func (m *Model) handleDayLoaded(msg dayLoadedMsg) {
	if msg.day != nil && m.readings != nil {
		if msg.variant < 0 {
			m.readings.Days[msg.key] = msg.day
		} else if day := m.readings.Days[msg.key]; day != nil && msg.variant < len(day.Variants) {
			days := m.readings.Days
			days[msg.key].Variants[msg.variant].Sections = msg.day.Sections
			days[msg.key].Variants[msg.variant].Fetched = true
			if err := data.SaveDay(msg.key, days[msg.key]); err != nil {
				m.status = "cache: " + shortError(err)
			}
		}
	}
	if m.loadingKey == msg.key && m.loadingVariant == msg.variant {
		m.loadingKey = ""
		m.loadingVariant = -2
	}
	switch {
	case msg.err == nil:
		if m.status == "loading "+displayDate(msg.key)+"…" {
			m.status = ""
		}
	case errors.Is(msg.err, data.ErrOffline):
		m.status = offlineStatus
	default:
		m.status = "load: " + shortError(msg.err)
	}
	if m.selectedKey() == msg.key {
		if msg.variant < 0 {
			m.variantIdx = defaultVariant(m.currentDay())
			m.tabIdx = 0
		}
		m.syncViewport()
	}
}

func (m Model) activeDayReady() bool {
	day := m.currentDay()
	if day == nil {
		return false
	}
	if len(day.Variants) > 0 {
		variant := m.variantIndex()
		return variant < len(day.Variants) && day.Variants[variant].Fetched
	}
	return len(day.Sections) > 0
}

func (m Model) loadVariantIndex() int {
	if day := m.currentDay(); day != nil && len(day.Variants) > 0 {
		return m.variantIndex()
	}
	return -1
}

func (m Model) variantIndex() int {
	day := m.currentDay()
	if day == nil || len(day.Variants) == 0 {
		return 0
	}
	if m.variantIdx < 0 || m.variantIdx >= len(day.Variants) {
		return 0
	}
	return m.variantIdx
}

func defaultVariant(day *usccb.Day) int {
	if day == nil || len(day.Variants) == 0 {
		return 0
	}
	for i, variant := range day.Variants {
		if strings.EqualFold(variant.Key, "Day") {
			return i
		}
	}
	return 0
}

func (m Model) selectedKey() string {
	if m.readings == nil || m.dateIdx < 0 || m.dateIdx >= len(m.readings.Order) {
		return ""
	}
	return m.readings.Order[m.dateIdx]
}

func (m Model) currentDay() *usccb.Day {
	key := m.selectedKey()
	if key == "" || m.readings == nil {
		return nil
	}
	return m.readings.Days[key]
}

func (m Model) currentTabs() []usccb.Tab {
	day := m.currentDay()
	if day == nil {
		return nil
	}
	if len(day.Variants) > 0 {
		variant := m.variantIndex()
		if variant >= len(day.Variants) || !day.Variants[variant].Fetched {
			return nil
		}
		return usccb.TabsFromSections(day.Variants[variant].Sections)
	}
	return day.Tabs()
}

func (m Model) episodeForCurrent() *podcast.Episode {
	if m.episodes == nil || m.episodes.ByDate == nil {
		return nil
	}
	return m.episodes.ByDate[m.selectedKey()]
}

func initialDateIndex(feed *usccb.Feed, date string) int {
	if index := indexForKey(feed, date); index >= 0 {
		return index
	}
	today := time.Now().Format("2006-01-02")
	if index := indexForKey(feed, today); index >= 0 {
		return index
	}
	latest := -1
	for i, key := range feed.Order {
		if key <= today {
			latest = i
		}
	}
	if latest >= 0 {
		return latest
	}
	return len(feed.Order) - 1
}

func indexForKey(feed *usccb.Feed, key string) int {
	if feed == nil || key == "" {
		return -1
	}
	for i, candidate := range feed.Order {
		if candidate == key {
			return i
		}
	}
	return -1
}

func tickCmd() tea.Cmd {
	return tea.Tick(500*time.Millisecond, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func pollAudioCmd(controller *audio.Controller) tea.Cmd {
	return func() tea.Msg {
		return audioStatusMsg{status: controller.Status()}
	}
}

func refreshCmd() tea.Cmd {
	return func() tea.Msg {
		readings, episodes, err := data.Refresh()
		return refreshedMsg{readings: readings, episodes: episodes, err: err}
	}
}

func loadDayCmd(key string) tea.Cmd {
	return func() tea.Msg {
		day, err := data.LoadDay(key)
		return dayLoadedMsg{key: key, variant: -1, day: day, err: err}
	}
}

func loadVariantCmd(key string, index int, url string) tea.Cmd {
	return func() tea.Msg {
		day, err := data.FetchVariant(url, key)
		return dayLoadedMsg{key: key, variant: index, day: day, err: err}
	}
}

func shortError(err error) string {
	if err == nil {
		return ""
	}
	message := strings.Join(strings.Fields(err.Error()), " ")
	runes := []rune(message)
	if len(runes) > 96 {
		message = string(runes[:93]) + "…"
	}
	return message
}

func formatSeconds(seconds float64) string {
	if seconds < 0 {
		seconds = 0
	}
	return podcast.FormatDuration(int(seconds + 0.5))
}

func displayDate(key string) string {
	parsed, err := time.Parse("2006-01-02", key)
	if err != nil {
		return key
	}
	return parsed.Format("02-01")
}

func fit(s string, width int) string {
	if width <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= width {
		return s
	}
	if width == 1 {
		return "…"
	}
	return string(runes[:width-1]) + "…"
}

func fitHeight(s string, height int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > height {
		lines = lines[:height]
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

func renderDivider(width int) string {
	if width <= 0 {
		return ""
	}
	return dividerStyle.Render(strings.Repeat("─", width))
}
