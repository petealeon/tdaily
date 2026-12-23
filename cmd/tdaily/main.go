// Command tdaily is a small reader for Catholic Daily Mass readings.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/petealeon/tdaily/internal/data"
	"github.com/petealeon/tdaily/internal/tui"
	"github.com/petealeon/tdaily/internal/usccb"
	"github.com/petealeon/tdaily/internal/version"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	flags := flag.NewFlagSet("tdaily", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	flags.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: tdaily [--date YYYY-MM-DD] | --print [DATE] | --json [DATE] | --version")
	}
	dateFlag := flags.String("date", "", "open this date in the TUI (YYYY-MM-DD)")
	printFlag := flags.Bool("print", false, "print a date's readings as plain text")
	jsonFlag := flags.Bool("json", false, "print a date's readings as JSON")
	versionFlag := flags.Bool("version", false, "print the version")

	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *versionFlag {
		fmt.Println(version.String())
		return 0
	}
	if *printFlag && *jsonFlag {
		fmt.Fprintln(os.Stderr, "tdaily: choose --print or --json, not both")
		return 2
	}

	positional := flags.Args()
	if *printFlag || *jsonFlag {
		date, ok := commandDate(*dateFlag, positional)
		if !ok {
			return 2
		}
		readings, _, err := data.Load()
		if readings == nil {
			fmt.Fprintln(os.Stderr, "tdaily: no readings available:", describeError(err))
			return 1
		}
		if err := data.EnsureDay(readings, date); err != nil {
			if readings.Days[date] == nil || !readings.Days[date].Ready() {
				fmt.Fprintln(os.Stderr, "tdaily:", describeError(err))
				return 1
			}
			fmt.Fprintln(os.Stderr, "tdaily: warning:", describeError(err))
		}
		if err := data.EnsureVariants(readings, date); err != nil {
			fmt.Fprintln(os.Stderr, "tdaily: some Mass readings could not be loaded:", describeError(err))
		}
		day, err := selectDay(readings, date)
		if err != nil {
			fmt.Fprintln(os.Stderr, "tdaily:", err)
			return 1
		}
		if *printFlag {
			fmt.Print(day.Plain())
		} else if err := writeJSON(day); err != nil {
			fmt.Fprintln(os.Stderr, "tdaily:", err)
			return 1
		}
		return 0
	}

	if len(positional) > 0 {
		fmt.Fprintln(os.Stderr, "tdaily: unexpected argument:", positional[0])
		return 2
	}
	date := ""
	if *dateFlag != "" {
		parsed, err := parseDate(*dateFlag)
		if err != nil {
			fmt.Fprintln(os.Stderr, "tdaily:", err)
			return 2
		}
		date = parsed
	}

	readings, episodes, err := data.Load()
	if readings == nil {
		fmt.Fprintln(os.Stderr, "tdaily: no readings available:", describeError(err))
		return 1
	}
	if date != "" {
		if err := data.EnsureDay(readings, date); err != nil && readings.Days[date] == nil {
			fmt.Fprintln(os.Stderr, "tdaily:", describeError(err))
			return 1
		}
	}

	model := tui.New(readings, episodes, date)
	model.SetError(err)
	program := tea.NewProgram(model, tea.WithAltScreen())
	if _, err := program.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "tdaily:", err)
		return 1
	}
	return 0
}

func commandDate(flagDate string, positional []string) (string, bool) {
	if len(positional) > 1 {
		fmt.Fprintln(os.Stderr, "tdaily: too many dates")
		return "", false
	}
	if flagDate != "" && len(positional) == 1 {
		fmt.Fprintln(os.Stderr, "tdaily: give the date once, either positionally or with --date")
		return "", false
	}
	date := flagDate
	if len(positional) == 1 {
		date = positional[0]
	}
	if date == "" {
		date = time.Now().Format("2006-01-02")
	}
	parsed, err := parseDate(date)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tdaily:", err)
		return "", false
	}
	return parsed, true
}

func parseDate(value string) (string, error) {
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		return "", fmt.Errorf("invalid date %q: want YYYY-MM-DD", value)
	}
	return parsed.Format("2006-01-02"), nil
}

func selectDay(feed *usccb.Feed, date string) (*usccb.Day, error) {
	if feed == nil || len(feed.Order) == 0 {
		return nil, fmt.Errorf("no readings in the feed")
	}
	if day := feed.Days[date]; day != nil {
		return day, nil
	}
	return nil, fmt.Errorf("no readings for %s; feed covers %s through %s", date, feed.Order[0], feed.Order[len(feed.Order)-1])
}

func writeJSON(day *usccb.Day) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(day)
}

func describeError(err error) string {
	if errors.Is(err, data.ErrOffline) {
		return "internet unavailable; connect and try again"
	}
	if err == nil {
		return "unknown error"
	}
	return err.Error()
}
