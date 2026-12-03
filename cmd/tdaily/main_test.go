package main

import (
	"strings"
	"testing"

	"github.com/petealeon/tdaily/internal/usccb"
)

func TestParseDate(t *testing.T) {
	got, err := parseDate("2026-12-03")
	if err != nil || got != "2026-12-03" {
		t.Fatalf("parseDate = %q, %v", got, err)
	}
	if _, err := parseDate("12-03-2026"); err == nil {
		t.Fatal("expected an error for a non-ISO date")
	}
}

func TestSelectDay(t *testing.T) {
	feed := &usccb.Feed{
		Days:  map[string]*usccb.Day{"2026-12-03": {Key: "2026-12-03"}},
		Order: []string{"2026-12-01", "2026-12-03"},
	}
	day, err := selectDay(feed, "2026-12-03")
	if err != nil || day.Key != "2026-12-03" {
		t.Fatalf("selectDay = %+v, %v", day, err)
	}
	_, err = selectDay(feed, "2026-12-04")
	if err == nil || !strings.Contains(err.Error(), "covers 2026-12-01 through 2026-12-03") {
		t.Fatalf("missing-date error = %v", err)
	}
}

func TestCommandDate(t *testing.T) {
	if got, ok := commandDate("", []string{"2026-12-03"}); !ok || got != "2026-12-03" {
		t.Fatalf("positional date = %q, %v", got, ok)
	}
	if _, ok := commandDate("2026-12-03", []string{"2026-12-04"}); ok {
		t.Fatal("expected duplicated dates to fail")
	}
	if _, ok := commandDate("", []string{"a", "b"}); ok {
		t.Fatal("expected too many dates to fail")
	}
}
