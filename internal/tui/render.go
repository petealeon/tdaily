package tui

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"

	"github.com/petealeon/tdaily/internal/podcast"
	"github.com/petealeon/tdaily/internal/usccb"
)

var (
	titleStyle        = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))
	dateTitleStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	dateStyle         = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	selectedDateStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("230")).Background(lipgloss.Color("24"))
	tabStyle          = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	activeTabStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("230")).Background(lipgloss.Color("24"))
	sectionStyle      = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))
	citationStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	italicRunStyle    = lipgloss.NewStyle().Italic(true).Foreground(lipgloss.Color("252"))
	normalRunStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	transportStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	mutedStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	dividerStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("238"))
	boxStyle          = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(lipgloss.Color("39")).
				Padding(1, 2)
	keyStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))
)

func (m Model) renderMain() string {
	body := lipgloss.JoinHorizontal(
		lipgloss.Top,
		m.renderDateRail(),
		dividerStyle.Render("│"),
		m.vp.View(),
	)
	return lipgloss.JoinVertical(
		lipgloss.Left,
		m.renderHeader(),
		m.renderTabs(),
		renderDivider(m.width),
		body,
		m.renderTransport(),
		m.renderStatus(),
	)
}

func (m Model) renderHeader() string {
	line := titleStyle.Render("tdaily")
	day := m.currentDay()
	if day == nil {
		return line
	}
	key := "  " + mutedStyle.Render(day.Key)
	if lipgloss.Width(line)+lipgloss.Width(key) <= m.width {
		line += key
	}
	available := m.width - lipgloss.Width(line) - 2
	if available > 0 && day.Title != "" {
		line += "  " + dateTitleStyle.Render(fit(day.Title, available))
	}
	return line
}

func (m Model) renderTabs() string {
	tabs := m.currentTabs()
	if len(tabs) == 0 {
		return mutedStyle.Render("no sections")
	}
	parts := make([]string, len(tabs))
	for i, tab := range tabs {
		label := " " + tab.Label + " "
		if i == m.tabIdx {
			parts[i] = activeTabStyle.Render(label)
		} else {
			parts[i] = tabStyle.Render(label)
		}
	}
	line := lipgloss.JoinHorizontal(lipgloss.Top, parts...)
	return lipgloss.NewStyle().MaxWidth(m.width).Render(line)
}

func (m Model) renderDateRail() string {
	height := m.vp.Height
	if m.readings == nil || len(m.readings.Order) == 0 || height <= 0 {
		return strings.Repeat("\n", max(height-1, 0))
	}
	dates := m.readings.Order
	start := m.dateIdx - height/2
	if start < 0 {
		start = 0
	}
	if maxStart := len(dates) - height; start > maxStart {
		start = maxStart
	}
	if start < 0 {
		start = 0
	}
	end := start + height
	if end > len(dates) {
		end = len(dates)
	}

	lines := make([]string, 0, height)
	for i := start; i < end; i++ {
		label := dates[i]
		if len(label) >= 10 {
			label = label[5:]
		}
		label = fit(label, railWidth-2)
		if i == m.dateIdx {
			lines = append(lines, selectedDateStyle.Width(railWidth).Render("› "+label))
		} else {
			lines = append(lines, dateStyle.Width(railWidth).Render("  "+label))
		}
	}
	for len(lines) < height {
		lines = append(lines, strings.Repeat(" ", railWidth))
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderTransport() string {
	if !m.audioStatus.Available {
		return transportStyle.Render(fit("audio: mpv not installed — read-only mode", m.width))
	}
	key := m.selectedKey()
	episode := m.episodeForCurrent()
	if episode == nil {
		return transportStyle.Render(fit("audio: no episode for "+key, m.width))
	}
	if m.audioKey != key {
		line := "audio: " + podcast.FormatDuration(episode.Duration) + "  space to play"
		return transportStyle.Render(fit(line, m.width))
	}

	state := "starting"
	if m.audioStatus.Loaded {
		if m.audioStatus.Playing {
			state = "playing"
		} else {
			state = "paused"
		}
	}
	duration := m.audioStatus.Duration
	if duration <= 0 {
		duration = float64(episode.Duration)
	}
	line := fmt.Sprintf("audio: %s  %s / %s", state, formatSeconds(m.audioStatus.Position), podcast.FormatDuration(int(duration+0.5)))
	if m.audioStatus.Err != "" {
		line += "  " + m.audioStatus.Err
	}
	return transportStyle.Render(fit(line, m.width))
}

func (m Model) renderStatus() string {
	line := m.status
	if line == "" {
		line = "r refresh  ? help  q quit"
	}
	return mutedStyle.Render(fit(line, m.width))
}

func (m Model) renderHelp() string {
	lines := []string{
		titleStyle.Render("tdaily — keys"),
		"",
		helpLine("j / ↓", "next date"),
		helpLine("k / ↑", "previous date"),
		helpLine("g / G", "first / last date"),
		helpLine("t", "today"),
		helpLine("Tab / ⇧Tab", "next / previous reading"),
		helpLine("PgUp / PgDn", "scroll text"),
		helpLine("space", "play / pause podcast"),
		helpLine("← / →", "seek 10 seconds"),
		helpLine("y", "copy current reading"),
		helpLine("r", "refresh both feeds"),
		helpLine("?", "close help"),
		helpLine("q / Ctrl+C", "quit"),
		"",
		mutedStyle.Render("Text: USCCB Daily Readings RSS (NAB-RE)"),
		mutedStyle.Render("Audio: USCCB Daily Mass Reading podcast"),
	}
	width := m.width - 4
	if width > 64 {
		width = 64
	}
	if width < 24 {
		width = 24
	}
	box := boxStyle.Width(width).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
}

func helpLine(keys, description string) string {
	return keyStyle.Render(fmt.Sprintf("%-13s", keys)) + " " + description
}

func renderTab(tab usccb.Tab, width int) string {
	if width < 10 {
		width = 10
	}
	var b strings.Builder
	for sectionIndex, section := range tab.Sections {
		if sectionIndex > 0 {
			b.WriteString("\n")
		}
		header := sectionStyle.Render(strings.ToUpper(section.Label))
		if section.Citation != "" {
			header += "  " + citationStyle.Render(fit(section.Citation, width-lipgloss.Width(header)-2))
		}
		b.WriteString(lipgloss.NewStyle().MaxWidth(width).Render(header))
		b.WriteString("\n\n")

		lastParagraph := -1
		for _, line := range section.Lines {
			if lastParagraph >= 0 && line.Par != lastParagraph {
				b.WriteString("\n")
			}
			lastParagraph = line.Par
			runs := line.Runs
			if len(runs) == 0 {
				runs = []usccb.Run{{Text: line.Text, Italic: line.Italic}}
			}
			for _, row := range wrapRuns(runs, width) {
				b.WriteString(row)
				b.WriteString("\n")
			}
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

type word struct {
	text   string
	italic bool
}

func wrapRuns(runs []usccb.Run, width int) []string {
	if width < 1 {
		width = 1
	}
	var words []word
	for _, run := range runs {
		for _, field := range strings.Fields(run.Text) {
			words = append(words, word{text: field, italic: run.Italic})
		}
	}
	if len(words) == 0 {
		return []string{""}
	}

	var rows []string
	var current []word
	currentWidth := 0
	flush := func() {
		if len(current) == 0 {
			return
		}
		parts := make([]string, len(current))
		for i, w := range current {
			if w.italic {
				parts[i] = italicRunStyle.Render(w.text)
			} else {
				parts[i] = normalRunStyle.Render(w.text)
			}
		}
		rows = append(rows, strings.Join(parts, " "))
		current = nil
		currentWidth = 0
	}

	for _, w := range words {
		wWidth := utf8.RuneCountInString(w.text)
		if len(current) > 0 && currentWidth+1+wWidth > width {
			flush()
		}
		if len(current) > 0 {
			currentWidth++
		}
		current = append(current, w)
		currentWidth += wWidth
	}
	flush()
	if len(rows) == 0 {
		rows = []string{""}
	}
	return rows
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
