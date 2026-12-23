package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/petealeon/tdaily/internal/audio"
	"github.com/petealeon/tdaily/internal/data"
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

func TestOfflineRefreshShowsCachedReadingsNotice(t *testing.T) {
	m := testModel(t)
	m = press(m, runeKey("G"))
	selection := m.selectedKey()

	offline := fmt.Errorf("%w: dial tcp: no route to host", data.ErrOffline)
	updated, _ := m.Update(refreshedMsg{err: offline})
	m = updated.(Model)

	if m.status != offlineStatus {
		t.Errorf("status = %q, want %q", m.status, offlineStatus)
	}
	if strings.Contains(m.status, "dial tcp") {
		t.Errorf("status leaked the transport error: %q", m.status)
	}
	if m.selectedKey() != selection {
		t.Errorf("selected date after offline refresh = %q, want %q", m.selectedKey(), selection)
	}
	if len(m.readings.Order) == 0 || len(m.episodes.ByDate) == 0 {
		t.Error("cached feeds were discarded after an offline refresh")
	}
}

func TestRefreshFailureStillReportsOtherErrors(t *testing.T) {
	m := testModel(t)
	updated, _ := m.Update(refreshedMsg{err: fmt.Errorf("readings feed: HTTP 503")})
	m = updated.(Model)
	if !strings.Contains(m.status, "HTTP 503") {
		t.Errorf("status = %q, want the feed error", m.status)
	}
	if strings.Contains(m.status, "offline") {
		t.Errorf("non-network error reported as offline: %q", m.status)
	}
}

func variantFeed() *usccb.Feed {
	day := &usccb.Day{
		Key:   "2026-12-25",
		Title: "The Nativity of the Lord (Christmas)",
		Variants: []*usccb.Variant{
			{
				Key:      "Vigil",
				Title:    "Vigil Mass",
				URL:      "https://example.com/vigil",
				Fetched:  true,
				Sections: []usccb.Section{{Label: "Reading 1", Citation: "Isa 62", Lines: []usccb.Line{{Text: "Vigil reading.", Par: 0}}}},
			},
			{
				Key:   "Day",
				Title: "Mass during the Day",
				URL:   "https://example.com/day",
			},
		},
	}
	return &usccb.Feed{
		Days:      map[string]*usccb.Day{"2026-12-25": day},
		Order:     []string{"2026-12-25"},
		FetchedAt: time.Now(),
	}
}

func TestVariantSelectorShowsAndSwitches(t *testing.T) {
	t.Setenv("TDAILY_CACHE_DIR", t.TempDir())
	feed := variantFeed()
	// Preload the Day variant so both choices are ready.
	feed.Days["2026-12-25"].Variants[1].Fetched = true
	feed.Days["2026-12-25"].Variants[1].Sections = []usccb.Section{{
		Label: "Gospel", Citation: "John 1", Lines: []usccb.Line{{Text: "Day gospel.", Par: 0}},
	}}
	m := New(feed, syntheticEpisodes(), "2026-12-25")
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(Model)
	if m.variantIndex() != 1 {
		t.Fatalf("default variant = %d, want Day (1)", m.variantIndex())
	}
	if m.vp.Height != 30-chromeHeight-1 {
		t.Errorf("viewport height = %d, want one row for the mass selector", m.vp.Height)
	}
	view := m.View()
	for _, want := range []string{"mass", "Mass during the Day", "2/2", "GOSPEL"} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q:\n%s", want, view)
		}
	}
	m = press(m, runeKey("["))
	if m.variantIndex() != 0 {
		t.Fatalf("variant after [ = %d, want 0", m.variantIndex())
	}
	if !strings.Contains(m.View(), "Vigil reading.") {
		t.Errorf("view did not switch to Vigil reading:\n%s", m.View())
	}
	m = press(m, runeKey("]"))
	if m.variantIndex() != 1 {
		t.Errorf("variant after ] = %d, want 1", m.variantIndex())
	}
}

func TestUnfetchedVariantLoads(t *testing.T) {
	t.Setenv("TDAILY_CACHE_DIR", t.TempDir())
	m := New(variantFeed(), syntheticEpisodes(), "2026-12-25")
	updated, cmd := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(Model)
	if cmd != nil {
		t.Errorf("unexpected cmd on window size: %v", cmd)
	}
	if m.variantIndex() != 1 || m.activeDayReady() {
		t.Fatalf("Day variant should start unfetched: idx=%d ready=%v", m.variantIndex(), m.activeDayReady())
	}
	if m.pending == nil || m.loadingKey != "2026-12-25" {
		t.Fatalf("New should queue a load: pending=%v loadingKey=%q", m.pending, m.loadingKey)
	}
	loaded := &usccb.Day{
		Key:      "2026-12-25",
		Sections: []usccb.Section{{Label: "Gospel", Citation: "John 1", Lines: []usccb.Line{{Text: "Day gospel.", Par: 0}}}},
	}
	updated, next := m.Update(dayLoadedMsg{key: "2026-12-25", variant: 1, day: loaded})
	m = updated.(Model)
	if next != nil {
		t.Errorf("unexpected follow-up cmd after variant loaded: %v", next)
	}
	if !m.activeDayReady() {
		t.Fatal("Day variant was not marked ready")
	}
	if m.loadingKey != "" {
		t.Errorf("loadingKey = %q after load", m.loadingKey)
	}
	if !strings.Contains(m.View(), "Day gospel.") {
		t.Errorf("view missing loaded variant reading:\n%s", m.View())
	}
}

func TestFutureDateLoadsOnSelection(t *testing.T) {
	t.Setenv("TDAILY_CACHE_DIR", t.TempDir())
	key := "2026-12-26"
	feed := syntheticFeed()
	feed.Days[key] = &usccb.Day{Key: key}
	feed.Order = append(feed.Order, key)

	m := New(feed, syntheticEpisodes(), key)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(Model)
	if m.selectedKey() != key {
		t.Fatalf("selected = %q, want %q", m.selectedKey(), key)
	}
	if m.pending == nil || !strings.Contains(m.View(), "Loading readings") {
		t.Errorf("placeholder date should start loading:\n%s", m.View())
	}
	loaded := &usccb.Day{
		Key:      key,
		Title:    "Future Day",
		Sections: []usccb.Section{{Label: "Reading 1", Citation: "Test 9:9", Lines: []usccb.Line{{Text: "Future reading.", Par: 0}}}},
	}
	updated, _ = m.Update(dayLoadedMsg{key: key, variant: -1, day: loaded})
	m = updated.(Model)
	if !m.activeDayReady() {
		t.Fatal("future day not applied")
	}
	if !strings.Contains(m.View(), "Future reading.") {
		t.Errorf("view missing future reading:\n%s", m.View())
	}
}

func TestSetErrorShowsOfflineNotice(t *testing.T) {
	m := testModel(t)
	m.SetError(fmt.Errorf("%w: no such host", data.ErrOffline))
	if m.status != offlineStatus {
		t.Errorf("status = %q, want %q", m.status, offlineStatus)
	}
	m.SetError(fmt.Errorf("cache readings: permission denied"))
	if !strings.Contains(m.status, "permission denied") {
		t.Errorf("non-network error status = %q", m.status)
	}
}
