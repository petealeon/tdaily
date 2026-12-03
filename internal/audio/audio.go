// Package audio controls the system mpv through its Unix-socket JSON IPC.
// mpv is optional: without it, the TUI remains a fully usable reader.
package audio

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

var (
	// ErrUnavailable is returned when mpv is not installed.
	ErrUnavailable = errors.New("mpv is not installed")
	// ErrNotPlaying is returned for seek/pause actions with no episode loaded.
	ErrNotPlaying = errors.New("no episode is loaded")
)

var requestID atomic.Int64

// Status is a snapshot of mpv's current state.
type Status struct {
	Available bool
	Loaded    bool
	Playing   bool
	Position  float64
	Duration  float64
	Err       string
}

// Controller owns a single idle mpv process. It starts the process lazily on
// first playback and controls it over JSON IPC; no socat or shell helper.
type Controller struct {
	mu        sync.Mutex
	available bool
	cmd       *exec.Cmd
	socket    string
	current   string
	lastErr   error
}

// New checks for mpv without starting it.
func New() *Controller {
	_, err := exec.LookPath("mpv")
	return &Controller{available: err == nil}
}

// Available reports whether mpv was found on PATH.
func (c *Controller) Available() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.available
}

// Toggle starts playback for url, or toggles pause if that episode is already
// loaded. Switching dates loads the new URL into the same mpv process.
func (c *Controller) Toggle(url string) error {
	if !c.Available() {
		c.setErr(ErrUnavailable)
		return ErrUnavailable
	}

	c.mu.Lock()
	needStart := c.cmd == nil
	needLoad := c.current != url
	c.mu.Unlock()

	if needStart {
		c.mu.Lock()
		err := c.startLocked()
		c.mu.Unlock()
		if err != nil {
			c.setErr(err)
			return err
		}
	}

	if needLoad {
		if _, err := c.call("loadfile", url, "replace"); err != nil {
			c.setErr(err)
			return err
		}
		c.mu.Lock()
		c.current = url
		c.mu.Unlock()
		if _, err := c.call("set_property", "pause", false); err != nil {
			c.setErr(err)
			return err
		}
		c.setErr(nil)
		return nil
	}

	paused, err := c.boolProperty("pause")
	if err != nil {
		c.setErr(err)
		return err
	}
	if _, err := c.call("set_property", "pause", !paused); err != nil {
		c.setErr(err)
		return err
	}
	c.setErr(nil)
	return nil
}

// Seek moves playback by seconds relative to the current position. It waits
// briefly for mpv to expose time-pos, because a seek issued in the instant
// after loadfile would otherwise fail before playback has started.
func (c *Controller) Seek(seconds float64) error {
	if !c.Available() {
		c.setErr(ErrUnavailable)
		return ErrUnavailable
	}
	if !c.Status().Loaded {
		c.setErr(ErrNotPlaying)
		return ErrNotPlaying
	}
	if err := c.waitFor("time-pos", 1500*time.Millisecond); err != nil {
		c.setErr(err)
		return err
	}
	if _, err := c.call("seek", seconds, "relative"); err != nil {
		c.setErr(err)
		return err
	}
	c.setErr(nil)
	return nil
}

// Status polls play/pause, position and duration from mpv.
func (c *Controller) Status() Status {
	s := Status{Available: c.Available()}
	c.mu.Lock()
	s.Loaded = c.current != "" && c.socket != ""
	if c.lastErr != nil {
		s.Err = c.lastErr.Error()
	}
	c.mu.Unlock()
	if !s.Loaded {
		return s
	}

	paused, err := c.boolProperty("pause")
	if err != nil {
		if s.Err == "" {
			s.Err = err.Error()
		}
		return s
	}
	s.Playing = !paused

	// A freshly loaded stream briefly reports these as unavailable. That is
	// normal buffering, not an error worth showing in the transport line.
	if pos, err := c.floatProperty("time-pos"); err == nil {
		s.Position = pos
	}
	if dur, err := c.floatProperty("duration"); err == nil {
		s.Duration = dur
	}
	return s
}

// Close stops mpv and removes its socket. It is safe to call more than once.
func (c *Controller) Close() {
	c.mu.Lock()
	cmd := c.cmd
	socket := c.socket
	c.cmd = nil
	c.socket = ""
	c.current = ""
	c.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	if socket != "" {
		_ = os.Remove(socket)
	}
}

func (c *Controller) startLocked() error {
	if c.cmd != nil {
		return nil
	}
	socket := filepath.Join(os.TempDir(), fmt.Sprintf("tdaily-mpv-%d.sock", os.Getpid()))
	_ = os.Remove(socket)

	cmd := exec.Command("mpv",
		"--no-config",
		"--idle=yes",
		"--force-window=no",
		"--no-video",
		"--msg-level=all=error",
		"--input-ipc-server="+socket,
	)
	cmd.Stdin = nil
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return err
	}
	c.cmd = cmd
	c.socket = socket
	go c.reap(cmd, socket)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("unix", socket, 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		time.Sleep(25 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	c.cmd = nil
	c.socket = ""
	_ = os.Remove(socket)
	return errors.New("mpv IPC socket did not appear")
}

func (c *Controller) reap(cmd *exec.Cmd, socket string) {
	_ = cmd.Wait()
	c.mu.Lock()
	if c.cmd == cmd {
		c.cmd = nil
		c.socket = ""
		c.current = ""
	}
	c.mu.Unlock()
	_ = os.Remove(socket)
}

func (c *Controller) call(args ...any) (json.RawMessage, error) {
	c.mu.Lock()
	socket := c.socket
	c.mu.Unlock()
	if socket == "" {
		return nil, ErrNotPlaying
	}

	conn, err := net.DialTimeout("unix", socket, 2*time.Second)
	if err != nil {
		return nil, fmt.Errorf("mpv IPC: %w", err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return nil, err
	}

	id := requestID.Add(1)
	payload, err := json.Marshal(map[string]any{"command": args, "request_id": id})
	if err != nil {
		return nil, err
	}
	if _, err := conn.Write(append(payload, '\n')); err != nil {
		return nil, fmt.Errorf("mpv IPC: %w", err)
	}

	dec := json.NewDecoder(bufio.NewReader(conn))
	for {
		var resp struct {
			RequestID int64           `json:"request_id"`
			Error     string          `json:"error"`
			Data      json.RawMessage `json:"data"`
		}
		if err := dec.Decode(&resp); err != nil {
			return nil, fmt.Errorf("mpv IPC: %w", err)
		}
		if resp.RequestID != id {
			continue // event message
		}
		if resp.Error != "" && resp.Error != "success" {
			return nil, fmt.Errorf("mpv: %s", resp.Error)
		}
		return resp.Data, nil
	}
}

func (c *Controller) boolProperty(name string) (bool, error) {
	raw, err := c.call("get_property", name)
	if err != nil {
		return false, err
	}
	var v bool
	if err := json.Unmarshal(raw, &v); err != nil {
		return false, fmt.Errorf("mpv property %s: %w", name, err)
	}
	return v, nil
}

func (c *Controller) floatProperty(name string) (float64, error) {
	raw, err := c.call("get_property", name)
	if err != nil {
		return 0, err
	}
	var v float64
	if err := json.Unmarshal(raw, &v); err != nil {
		return 0, fmt.Errorf("mpv property %s: %w", name, err)
	}
	return v, nil
}

func (c *Controller) waitFor(name string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var last error
	for {
		if _, err := c.floatProperty(name); err == nil {
			return nil
		} else {
			last = err
		}
		if time.Now().After(deadline) {
			return last
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (c *Controller) setErr(err error) {
	c.mu.Lock()
	c.lastErr = err
	c.mu.Unlock()
}
