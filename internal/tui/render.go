package tui

import (
	"fmt"
	"math"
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
	playerStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	playerLabelStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))
	playerFullStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("39"))
	playerEmptyStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("238"))
	mutedStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	dividerStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("238"))
	keyStyle          = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))
)

func (m Model) renderMain() string {
	body := lipgloss.JoinHorizontal(
		lipgloss.Top,
		m.renderDateRail(),
		dividerStyle.Render("│"),
		m.vp.View(),
	)
	parts := []string{m.renderHeader(), m.renderTransport()}
	if day := m.currentDay(); day != nil && len(day.Variants) > 0 {
		parts = append(parts, m.renderVariants())
	}
	parts = append(parts, m.renderTabs(), renderDivider(m.width), body, m.renderStatus())
	return lipgloss.JoinVertical(lipgloss.Left, parts...)
}

func (m Model) renderVariants() string {
	day := m.currentDay()
	if day == nil || len(day.Variants) == 0 {
		return ""
	}
	idx := m.variantIndex()
	title := day.Variants[idx].Title
	if title == "" {
		title = day.Variants[idx].Key
	}
	hint := fmt.Sprintf("%d/%d  [ ] change", idx+1, len(day.Variants))
	line := keyStyle.Render("mass") + playerStyle.Render("  ‹ "+title+" ›  "+hint)
	return lipgloss.NewStyle().MaxWidth(m.width).Render(line)
}

func (m Model) renderHeader() string {
	line := titleStyle.Render("tdaily")
	right := mutedStyle.Render("? help")
	reserve := 0
	if m.width >= 50 {
		reserve = lipgloss.Width(right) + 2
	}

	day := m.currentDay()
	if day != nil {
		key := "  " + mutedStyle.Render(displayDate(day.Key))
		if lipgloss.Width(line)+lipgloss.Width(key) <= m.width-reserve {
			line += key
		}
		available := m.width - lipgloss.Width(line) - 2 - reserve
		if available > 0 && day.Title != "" {
			line += "  " + dateTitleStyle.Render(fit(day.Title, available))
		}
	}

	gap := m.width - lipgloss.Width(line) - lipgloss.Width(right)
	if reserve > 0 && gap >= 2 {
		return line + strings.Repeat(" ", gap) + right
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
		label := fit(displayDate(dates[i]), railWidth-2)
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
		return m.playerText("mpv not installed — read-only mode")
	}
	key := m.selectedKey()
	episode := m.episodeForCurrent()
	if episode == nil {
		return m.playerText("no episode for " + displayDate(key))
	}
	if m.audioKey != key {
		return m.playerText(podcast.FormatDuration(episode.Duration) + "  space to play")
	}

	duration := m.audioStatus.Duration
	if duration <= 0 {
		duration = float64(episode.Duration)
	}
	if m.audioStatus.Ended {
		return m.playerLine("■", "finished", formatSeconds(duration), podcast.FormatDuration(int(duration+0.5)), 1, "space replay · ←/→ seek")
	}

	icon := "…"
	state := "starting"
	if m.audioStatus.Loaded {
		switch {
		case m.audioStatus.Playing:
			icon = "▶"
			state = "playing"
		case m.audioStatus.Position > 0 || m.audioStatus.Duration > 0:
			icon = "⏸"
			state = "paused"
		}
	}
	percent := 0.0
	if duration > 0 {
		percent = m.audioStatus.Position / duration
	}
	hint := "space pause · ←/→ seek"
	if state == "paused" {
		hint = "space resume · ←/→ seek"
	}
	return m.playerLine(icon, state, formatSeconds(m.audioStatus.Position), podcast.FormatDuration(int(duration+0.5)), percent, hint)
}

func (m Model) playerText(text string) string {
	line := playerLabelStyle.Render("audio") + playerStyle.Render("  ·  "+text)
	return lipgloss.NewStyle().MaxWidth(m.width).Render(line)
}

func (m Model) playerLine(icon, state, position, duration string, percent float64, hint string) string {
	base := playerLabelStyle.Render("audio") + playerStyle.Render("  "+icon+" "+state+"  "+position+" / "+duration)
	if m.width < 88 {
		hint = ""
	}
	barWidth := m.width - lipgloss.Width(base) - 2
	if hint != "" {
		barWidth -= lipgloss.Width(hint) + 2
	}
	if barWidth > 48 {
		barWidth = 48
	}
	line := base
	if barWidth >= 6 {
		line += "  " + progressBar(percent, barWidth)
	}
	if hint != "" {
		gap := m.width - lipgloss.Width(line) - lipgloss.Width(hint)
		if gap >= 2 {
			line += strings.Repeat(" ", gap) + playerStyle.Render(hint)
		}
	}
	return lipgloss.NewStyle().MaxWidth(m.width).Render(line)
}

func progressBar(percent float64, width int) string {
	if width < 1 {
		return ""
	}
	if percent < 0 {
		percent = 0
	}
	if percent > 1 {
		percent = 1
	}
	filled := int(math.Round(percent * float64(width)))
	if filled > width {
		filled = width
	}
	return playerFullStyle.Render(strings.Repeat("━", filled)) +
		playerEmptyStyle.Render(strings.Repeat("─", width-filled))
}

func (m Model) renderStatus() string {
	line := m.status
	if line == "" {
		line = m.defaultHints()
	}
	return mutedStyle.Render(fit(line, m.width))
}

func (m Model) defaultHints() string {
	switch {
	case m.width >= 96:
		return "j/k date · Tab reading · PgUp/PgDn scroll · space audio · ←/→ seek · y copy · r refresh · ? help"
	case m.width >= 85:
		return "j/k date · Tab reading · PgUp/PgDn scroll · space audio · y copy · r refresh · ? help"
	case m.width >= 64:
		return "j/k date · Tab reading · PgUp/PgDn scroll · space audio · ? help"
	case m.width >= 50:
		return "j/k date · Tab reading · PgUp/PgDn scroll · ? help"
	default:
		return "j/k date · Tab reading · ? help"
	}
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
