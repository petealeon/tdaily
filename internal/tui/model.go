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

// Model is the whole TUI: date rail, reading tabs, viewport, transport, help.
type Model struct {
	readings *usccb.Feed
	episodes *podcast.Feed
	audio    *audio.Controller

	vp      viewport.Model
	dateIdx int
	tabIdx  int

	width      int
	height     int
	help       bool
	helpScroll int
	status     string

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
	if data.Stale(readings, episodes) {
		m.status = "cache is stale; press r to refresh"
	}
	m.syncViewport()
	return m
}

// SetStatus replaces the status line, used for an initial offline warning.
func (m *Model) SetStatus(s string) {
	m.status = s
}

// Init starts the quiet audio poll used by the transport line.
func (m Model) Init() tea.Cmd {
	return tickCmd()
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

	case refreshedMsg:
		key := m.selectedKey()
		if msg.readings != nil {
			m.readings = msg.readings
		}
		if msg.episodes != nil {
			m.episodes = msg.episodes
		}
		m.restoreKey(key)
		if msg.err != nil {
			m.status = "refresh: " + shortError(msg.err)
		} else {
			m.status = "feeds refreshed"
		}
		m.syncViewport()
		return m, nil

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
		return true, nil
	case tea.KeyDown:
		m.moveDate(1)
		return true, nil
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
	case "k":
		m.moveDate(-1)
	case "g":
		if m.readings != nil {
			m.selectDate(0)
		}
	case "G":
		if m.readings != nil {
			m.selectDate(len(m.readings.Order) - 1)
		}
	case "t":
		m.goToday()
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
	latest := len(m.readings.Order) - 1
	m.selectDate(latest)
	m.status = "today (" + displayDate(today) + ") is not in the feed; showing " + displayDate(m.readings.Order[latest])
}

func (m *Model) layout() {
	width := m.width - railWidth - 1
	if width < 10 {
		width = 10
	}
	height := m.height - chromeHeight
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
		return
	}
	if m.dateIdx < 0 {
		m.dateIdx = 0
	}
	if m.dateIdx >= len(m.readings.Order) {
		m.dateIdx = len(m.readings.Order) - 1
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
	if index := indexForKey(feed, time.Now().Format("2006-01-02")); index >= 0 {
		return index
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
