package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/petealeon/tdaily/internal/audio"
	"github.com/petealeon/tdaily/internal/podcast"
	"github.com/petealeon/tdaily/internal/usccb"
)

func syntheticFeed() *usccb.Feed {
	day := func(key, title string) *usccb.Day {
		return &usccb.Day{
			Key:   key,
			Title: title,
			Sections: []usccb.Section{
				{
					Label:    "Reading 1",
					Citation: "Test 1:1",
					Lines: []usccb.Line{{
						Text: "Alpha beta gamma delta epsilon.",
						Par:  0,
						Runs: []usccb.Run{{Text: "Alpha beta gamma delta epsilon."}},
					}},
				},
				{
					Label:    "Responsorial Psalm",
					Citation: "Test 2:2",
					Lines: []usccb.Line{{
						Text: "R. Refrain.",
						Par:  0,
						Runs: []usccb.Run{{Text: "R. Refrain.", Italic: true}},
					}},
				},
				{
					Label:    "Gospel",
					Citation: "Test 3:3",
					Lines: []usccb.Line{{
						Text: "One two three four five six.",
						Par:  0,
						Runs: []usccb.Run{{Text: "One two three four five six."}},
					}},
				},
			},
		}
	}
	return &usccb.Feed{
		Days: map[string]*usccb.Day{
			"2026-12-02": day("2026-12-02", "Test Day Two"),
			"2026-12-03": day("2026-12-03", "Test Day Three"),
		},
		Order:     []string{"2026-12-02", "2026-12-03"},
		FetchedAt: time.Now(),
	}
}

func syntheticEpisodes() *podcast.Feed {
	return &podcast.Feed{
		ByDate: map[string]*podcast.Episode{
			"2026-12-03": {
				Title:    "Test episode for December 3, 2026",
				URL:      "https://example.com/episode.mp3",
				Duration: 60,
			},
		},
		FetchedAt: time.Now(),
	}
}

func testModel(t *testing.T) Model {
	t.Helper()
	m := New(syntheticFeed(), syntheticEpisodes(), "2026-12-02")
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return updated.(Model)
}

func press(m Model, msg tea.KeyMsg) Model {
	updated, _ := m.Update(msg)
	return updated.(Model)
}

func runeKey(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func TestWindowSizeLaysOutViewport(t *testing.T) {
	m := testModel(t)
	if m.vp.Width != 100-railWidth-1 {
		t.Errorf("viewport width = %d", m.vp.Width)
	}
	if m.vp.Height != 30-chromeHeight {
		t.Errorf("viewport height = %d", m.vp.Height)
	}
}

func TestDateNavigation(t *testing.T) {
	m := testModel(t)
	if m.selectedKey() != "2026-12-02" {
		t.Fatalf("initial date = %q", m.selectedKey())
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyDown})
	if m.selectedKey() != "2026-12-03" {
		t.Errorf("down selected %q", m.selectedKey())
	}
	m = press(m, runeKey("g"))
	if m.selectedKey() != "2026-12-02" {
		t.Errorf("g selected %q", m.selectedKey())
	}
	m = press(m, runeKey("G"))
	if m.selectedKey() != "2026-12-03" {
		t.Errorf("G selected %q", m.selectedKey())
	}
	m = press(m, runeKey("k"))
	if m.selectedKey() != "2026-12-02" {
		t.Errorf("k selected %q", m.selectedKey())
	}
}

func TestTabNavigation(t *testing.T) {
	m := testModel(t)
	tabs := m.currentTabs()
	if len(tabs) != 3 {
		t.Fatalf("tabs = %d, want 3", len(tabs))
	}
	if m.tabIdx != 0 {
		t.Fatalf("initial tab = %d", m.tabIdx)
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyTab})
	if m.tabIdx != 1 {
		t.Errorf("Tab selected tab %d", m.tabIdx)
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyShiftTab})
	if m.tabIdx != 0 {
		t.Errorf("Shift+Tab selected tab %d", m.tabIdx)
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyShiftTab})
	if m.tabIdx != len(tabs)-1 {
		t.Errorf("Shift+Tab should wrap to %d, got %d", len(tabs)-1, m.tabIdx)
	}
}

func TestHelpOverlayOpensAndCloses(t *testing.T) {
	m := testModel(t)
	m = press(m, runeKey("?"))
	if !m.help {
		t.Fatal("help did not open")
	}
	view := m.View()
	for _, want := range []string{"tdaily — help", "Shift+Tab", "refresh both official feeds"} {
		if !strings.Contains(view, want) {
			t.Errorf("help view missing %q:\n%s", want, view)
		}
	}
	m = press(m, runeKey("q"))
	if m.help {
		t.Error("q should close help rather than quit")
	}
}

func TestHelpScrollsOnShortTerminal(t *testing.T) {
	m := New(syntheticFeed(), syntheticEpisodes(), "2026-12-02")
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 12})
	m = updated.(Model)
	m = press(m, runeKey("?"))
	m = press(m, tea.KeyMsg{Type: tea.KeyPgDown})
	if m.helpScroll == 0 {
		t.Fatal("PgDn did not scroll help")
	}
	m = press(m, runeKey("G"))
	if m.helpScroll == 0 {
		t.Fatal("G did not jump to the bottom of help")
	}
	m = press(m, runeKey("g"))
	if m.helpScroll != 0 {
		t.Errorf("g left helpScroll at %d", m.helpScroll)
	}
}

func TestViewShowsReaderChrome(t *testing.T) {
	m := testModel(t)
	view := m.View()
	for _, want := range []string{"tdaily", "? help", "02-12", "READING", "PSALM", "GOSPEL", "Tab reading", "r refresh"} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "2026-12-02") {
		t.Errorf("date should be displayed as DD-MM:\n%s", view)
	}
}

func TestAudioPlayerShowsProgressBar(t *testing.T) {
	m := testModel(t)
	m = press(m, runeKey("G"))
	m.audioKey = m.selectedKey()
	m.audioStatus = audio.Status{
		Available: true,
		Loaded:    true,
		Playing:   true,
		Position:  30,
		Duration:  60,
	}
	view := m.View()
	for _, want := range []string{"audio  ▶ playing", "━", "─"} {
		if !strings.Contains(view, want) {
			t.Errorf("player missing %q:\n%s", want, view)
		}
	}
}

func TestEndedAudioShowsFinishedState(t *testing.T) {
	m := testModel(t)
	m = press(m, runeKey("G"))
	m.audioKey = m.selectedKey()
	m.audioStatus = audio.Status{
		Available: true,
		Loaded:    true,
		Ended:     true,
		Duration:  178,
	}
	view := m.View()
	if !strings.Contains(view, "audio  ■ finished") {
		t.Errorf("view missing finished audio state:\n%s", view)
	}
	if strings.Contains(view, "audio  ▶ playing 0:00") {
		t.Errorf("ended audio still rendered as playing at 0:00:\n%s", view)
	}
}

func TestTodayFallsBackToNewestAvailable(t *testing.T) {
	feed := syntheticFeed()
	feed.Days = map[string]*usccb.Day{
		"1999-12-01": feed.Days["2026-12-02"],
		"1999-12-02": feed.Days["2026-12-03"],
	}
	feed.Order = []string{"1999-12-01", "1999-12-02"}
	m := New(feed, syntheticEpisodes(), "")
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(Model)
	m = press(m, runeKey("t"))
	if m.selectedKey() != "1999-12-02" {
		t.Errorf("t selected %q, want newest available date", m.selectedKey())
	}
	if !strings.Contains(m.status, "not in the feed") {
		t.Errorf("status = %q, want today-unavailable notice", m.status)
	}
}

func TestDisplayDate(t *testing.T) {
	if got := displayDate("2026-12-03"); got != "03-12" {
		t.Errorf("displayDate = %q, want 03-12", got)
	}
}

func TestPageDownScrollsReading(t *testing.T) {
	feed := syntheticFeed()
	day := feed.Days["2026-12-02"]
	for i := 0; i < 40; i++ {
		day.Sections[0].Lines = append(day.Sections[0].Lines, usccb.Line{
			Text: "Synthetic line for scrolling.",
			Par:  1,
			Runs: []usccb.Run{{Text: "Synthetic line for scrolling."}},
		})
	}
	m := New(feed, syntheticEpisodes(), "2026-12-02")
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 60, Height: 12})
	m = updated.(Model)
	if m.vp.YOffset != 0 {
		t.Fatalf("initial offset = %d", m.vp.YOffset)
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyPgDown})
	if m.vp.YOffset == 0 {
		t.Error("PgDn did not scroll the viewport")
	}
}

func TestSpaceWithoutMPVReportsUnavailable(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	m := testModel(t)
	m = press(m, runeKey("G"))
	m = press(m, runeKey(" "))
	if !strings.Contains(m.status, "mpv is not installed") {
		t.Errorf("status = %q", m.status)
	}
}

func TestCopyWithoutClipboardIsHarmless(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	m := testModel(t)
	m = press(m, runeKey("y"))
	if !strings.Contains(m.status, "no clipboard tool") {
		t.Errorf("status = %q", m.status)
	}
}

func TestRefreshedFeedKeepsSelectedDate(t *testing.T) {
	m := testModel(t)
	m = press(m, runeKey("G"))
	m = press(m, runeKey("?"))
	m = press(m, runeKey("q"))

	updated, _ := m.Update(refreshedMsg{readings: syntheticFeed(), episodes: syntheticEpisodes()})
	m = updated.(Model)
	if m.selectedKey() != "2026-12-03" {
		t.Errorf("selected date after refresh = %q", m.selectedKey())
	}
	if m.status != "feeds refreshed" {
		t.Errorf("status = %q", m.status)
	}
}
