package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

type helpEntry struct {
	keys string
	desc string
}

type helpGroup struct {
	title   string
	entries []helpEntry
}

var helpGroups = []helpGroup{
	{
		title: "Dates",
		entries: []helpEntry{
			{"j / ↓", "next date"},
			{"k / ↑", "previous date"},
			{"g / G", "oldest / newest date"},
			{"t", "jump to today when it is available"},
			{"[ / ]", "previous / next Mass when a day has more than one"},
		},
	},
	{
		title: "Readings",
		entries: []helpEntry{
			{"Tab", "next reading (Reading I, Psalm, Gospel)"},
			{"Shift+Tab", "previous reading"},
			{"PgDn / PgUp", "scroll down / up through the reading"},
		},
	},
	{
		title: "Podcast",
		entries: []helpEntry{
			{"space", "play, pause, or replay the selected day's episode"},
			{"← / →", "seek back / forward 10 seconds"},
			{"finished", "press space to replay after an episode ends"},
		},
	},
	{
		title: "Actions",
		entries: []helpEntry{
			{"y", "copy the current reading"},
			{"r", "refresh both official feeds"},
			{"?", "open or close this help"},
			{"q / Ctrl+C", "quit"},
		},
	},
	{
		title: "Help",
		entries: []helpEntry{
			{"j / k", "scroll one line"},
			{"PgDn / PgUp", "scroll one page"},
			{"g / G", "top / bottom"},
			{"Esc / q", "close help"},
		},
	},
	{
		title: "About",
		entries: []helpEntry{
			{"Text", "USCCB Daily Readings RSS and daily readings pages (NAB-RE)"},
			{"Audio", "USCCB Daily Mass Reading podcast"},
			{"Dates", "recent dates plus future dates with a podcast episode"},
		},
	},
}

func (m Model) helpLines() []string {
	width := 60
	if m.width > 0 {
		width = min(96, max(24, m.width-4))
	}
	keyWidth := min(20, max(10, width/4))
	descWidth := max(1, width-keyWidth-4)

	var lines []string
	for gi, group := range helpGroups {
		if gi > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, sectionStyle.Render(strings.ToUpper(group.title)))
		for _, entry := range group.entries {
			parts := wrapHelpText(entry.desc, descWidth)
			for i, part := range parts {
				key := ""
				if i == 0 {
					key = fmt.Sprintf("%-*s", keyWidth, entry.keys)
				}
				lines = append(lines, "  "+keyStyle.Render(key)+"  "+part)
			}
		}
	}
	return lines
}

func wrapHelpText(text string, width int) []string {
	if width < 1 {
		width = 1
	}
	words := strings.Fields(text)
	if len(words) == 0 {
		return []string{""}
	}

	var lines []string
	current := ""
	for _, word := range words {
		wordWidth := len([]rune(word))
		if current == "" {
			if wordWidth > width {
				lines = append(lines, fit(word, width))
			} else {
				current = word
			}
			continue
		}
		if len([]rune(current))+1+wordWidth <= width {
			current += " " + word
			continue
		}
		lines = append(lines, current)
		current = ""
		if wordWidth > width {
			lines = append(lines, fit(word, width))
		} else {
			current = word
		}
	}
	if current != "" {
		lines = append(lines, current)
	}
	return lines
}

func (m Model) helpPageSize() int {
	return max(1, m.height-4)
}

func (m *Model) clampHelpScroll() {
	maxScroll := max(0, len(m.helpLines())-m.helpPageSize())
	if m.helpScroll < 0 {
		m.helpScroll = 0
	}
	if m.helpScroll > maxScroll {
		m.helpScroll = maxScroll
	}
}

func (m Model) renderHelp() string {
	page := m.helpPageSize()
	lines := m.helpLines()
	maxScroll := max(0, len(lines)-page)
	scroll := m.helpScroll
	if scroll < 0 {
		scroll = 0
	}
	if scroll > maxScroll {
		scroll = maxScroll
	}
	end := min(len(lines), scroll+page)
	body := ""
	if scroll < end {
		body = strings.Join(lines[scroll:end], "\n")
	}
	body = fitHeight(body, page)
	footer := mutedStyle.Render(fit("j/k scroll · PgUp/PgDn page · g/G top/bottom · Esc close", m.width))
	return m.helpHeader() + "\n\n" + body + "\n" + footer
}

func (m Model) helpHeader() string {
	left := titleStyle.Render("tdaily — help")
	right := mutedStyle.Render("Esc closes")
	gap := m.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return fit(left, m.width)
	}
	return left + strings.Repeat(" ", gap) + right
}
