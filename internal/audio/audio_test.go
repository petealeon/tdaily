package audio

import (
	"encoding/json"
	"errors"
	"net"
	"path/filepath"
	"testing"
)

func fakeMPV(t *testing.T, reply func(command []any) map[string]any) string {
	t.Helper()
	socket := filepath.Join(t.TempDir(), "mpv.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		var req struct {
			Command   []any `json:"command"`
			RequestID int64 `json:"request_id"`
		}
		if err := json.NewDecoder(conn).Decode(&req); err != nil {
			return
		}
		resp := reply(req.Command)
		resp["request_id"] = req.RequestID
		b, err := json.Marshal(resp)
		if err != nil {
			return
		}
		_, _ = conn.Write(append(b, '\n'))
	}()
	return socket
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
		return map[string]any{"error": "success", "data": 42.5}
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
	if _, err := c.boolProperty("pause"); err == nil {
		t.Fatal("expected property error")
	}
}
