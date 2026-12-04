package audio

import (
	"encoding/json"
	"errors"
	"net"
	"os/exec"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
)

type commandLog struct {
	mu       sync.Mutex
	commands [][]any
}

func (l *commandLog) add(command []any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.commands = append(l.commands, append([]any(nil), command...))
}

func (l *commandLog) has(want ...any) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, command := range l.commands {
		if reflect.DeepEqual(command, want) {
			return true
		}
	}
	return false
}

func success(data any) map[string]any {
	return map[string]any{"error": "success", "data": data}
}

func fakeMPV(t *testing.T, reply func(command []any) map[string]any) string {
	t.Helper()
	socket, _ := fakeMPVWithLog(t, reply)
	return socket
}

func fakeMPVWithLog(t *testing.T, reply func(command []any) map[string]any) (string, *commandLog) {
	t.Helper()
	socket := filepath.Join(t.TempDir(), "mpv.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	log := &commandLog{}
	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				dec := json.NewDecoder(conn)
				for {
					var req struct {
						Command   []any `json:"command"`
						RequestID int64 `json:"request_id"`
					}
					if err := dec.Decode(&req); err != nil {
						return
					}
					log.add(req.Command)
					resp := reply(req.Command)
					resp["request_id"] = req.RequestID
					b, err := json.Marshal(resp)
					if err != nil {
						return
					}
					if _, err := conn.Write(append(b, '\n')); err != nil {
						return
					}
				}
			}(conn)
		}
	}()
	return socket, log
}

func TestNewReportsUnavailable(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if New().Available() {
		t.Fatal("mpv should not be found with an empty PATH")
	}
}

func TestToggleRequiresMPV(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	c := New()
	if err := c.Toggle("https://example.com/episode.mp3"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Toggle error = %v, want ErrUnavailable", err)
	}
}

func TestFloatPropertyThroughIPC(t *testing.T) {
	socket := fakeMPV(t, func(command []any) map[string]any {
		if len(command) != 2 || command[0] != "get_property" {
			t.Errorf("unexpected command: %v", command)
		}
		return success(42.5)
	})
	c := &Controller{socket: socket}
	got, err := c.floatProperty("time-pos")
	if err != nil {
		t.Fatal(err)
	}
	if got != 42.5 {
		t.Errorf("time-pos = %v, want 42.5", got)
	}
}

func TestIPCPropertyError(t *testing.T) {
	socket := fakeMPV(t, func([]any) map[string]any {
		return map[string]any{"error": "property unavailable"}
	})
	c := &Controller{socket: socket}
	if _, err := c.boolProperty("pause"); !errors.Is(err, errPropertyUnavailable) {
		t.Fatalf("property error = %v, want errPropertyUnavailable", err)
	}
}

func TestStatusReportsEndedAtEOF(t *testing.T) {
	socket := fakeMPV(t, func(command []any) map[string]any {
		if len(command) == 2 && command[0] == "get_property" {
			switch command[1] {
			case "idle-active":
				return success(true)
			case "pause":
				return success(false)
			}
		}
		return map[string]any{"error": "unexpected command"}
	})
	c := &Controller{
		available:    true,
		socket:       socket,
		current:      "https://example.com/episode.mp3",
		lastDuration: 178,
	}
	s := c.Status()
	if !s.Loaded || !s.Ended {
		t.Fatalf("status = %+v, want loaded and ended", s)
	}
	if s.Playing {
		t.Error("an ended episode must not report playing")
	}
	if s.Position != 0 {
		t.Errorf("position = %v, want 0", s.Position)
	}
	if s.Duration != 178 {
		t.Errorf("duration = %v, want cached duration 178", s.Duration)
	}
	if s.Err != "" {
		t.Errorf("ended status has error %q", s.Err)
	}
}

func TestStatusIgnoresTransientPropertyUnavailable(t *testing.T) {
	socket := fakeMPV(t, func(command []any) map[string]any {
		if len(command) == 2 && command[0] == "get_property" {
			switch command[1] {
			case "idle-active":
				return success(false)
			case "pause":
				return map[string]any{"error": "property unavailable"}
			}
		}
		return map[string]any{"error": "unexpected command"}
	})
	c := &Controller{
		available: true,
		socket:    socket,
		current:   "https://example.com/episode.mp3",
	}
	s := c.Status()
	if s.Ended {
		t.Error("buffering episode should not be marked ended")
	}
	if s.Err != "" {
		t.Errorf("transient property error leaked into status: %q", s.Err)
	}
}

func TestToggleRestartsEndedEpisode(t *testing.T) {
	var mu sync.Mutex
	idle := true
	socket, log := fakeMPVWithLog(t, func(command []any) map[string]any {
		if len(command) == 2 && command[0] == "get_property" && command[1] == "idle-active" {
			mu.Lock()
			value := idle
			mu.Unlock()
			return success(value)
		}
		if len(command) >= 1 {
			switch command[0] {
			case "loadfile":
				mu.Lock()
				idle = false
				mu.Unlock()
				return success(nil)
			case "set_property":
				return success(nil)
			}
		}
		return map[string]any{"error": "unexpected command"}
	})

	url := "https://example.com/episode.mp3"
	c := &Controller{
		available: true,
		cmd:       &exec.Cmd{},
		socket:    socket,
		current:   url,
	}
	if err := c.Toggle(url); err != nil {
		t.Fatal(err)
	}
	if !log.has("loadfile", url, "replace") {
		t.Error("space after EOF should reload the episode")
	}
	if !log.has("set_property", "pause", false) {
		t.Error("reloaded episode should start playing")
	}
}

func TestSeekAtEOFReplaysNearEnd(t *testing.T) {
	var mu sync.Mutex
	idle := true
	socket, log := fakeMPVWithLog(t, func(command []any) map[string]any {
		if len(command) == 2 && command[0] == "get_property" {
			switch command[1] {
			case "idle-active":
				mu.Lock()
				value := idle
				mu.Unlock()
				return success(value)
			case "time-pos":
				return success(0.0)
			}
		}
		if len(command) >= 1 {
			switch command[0] {
			case "loadfile":
				mu.Lock()
				idle = false
				mu.Unlock()
				return success(nil)
			case "set_property", "seek":
				return success(nil)
			}
		}
		return map[string]any{"error": "unexpected command"}
	})

	url := "https://example.com/episode.mp3"
	c := &Controller{
		available:    true,
		socket:       socket,
		current:      url,
		lastDuration: 178,
	}
	if err := c.Seek(-10); err != nil {
		t.Fatal(err)
	}
	if !log.has("loadfile", url, "replace") {
		t.Error("seek after EOF should restart the episode")
	}
	if !log.has("seek", 168.0, "absolute") {
		t.Error("seek after EOF should seek relative to the known duration")
	}
}
