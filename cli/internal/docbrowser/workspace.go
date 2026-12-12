package docbrowser

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/DocumentDrivenDX/ddx/internal/docgraph"
)

// Workspace reserves one loopback origin for the server-side graph, outside
// the checkouts. A named workspace needs a port on first use.
func Workspace(name string, port int, explicitPort bool) (string, int, error) {
	if !docgraph.ValidProjectName(name) || len(name) > 128 {
		return "", 0, fmt.Errorf("invalid document browser workspace %q", name)
	}
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", 0, err
		}
		state = filepath.Join(home, ".local", "state")
	}
	if !filepath.IsAbs(state) {
		return "", 0, errors.New("XDG_STATE_HOME must be an absolute path")
	}

	root := filepath.Join(state, "ddx", "doc-browser")
	dir := filepath.Join(root, name)
	record := filepath.Join(dir, "port")
	saved, err := os.ReadFile(record)
	switch {
	case err == nil:
		bound, err := strconv.Atoi(strings.TrimSpace(string(saved)))
		if err != nil || bound < 1 || bound > 65535 {
			return "", 0, fmt.Errorf("invalid saved port for workspace %q", name)
		}
		if explicitPort && bound != port {
			return "", 0, fmt.Errorf("workspace %q is tied to 127.0.0.1:%d", name, bound)
		}
		port = bound
	case !errors.Is(err, os.ErrNotExist):
		return "", 0, err
	case name != "default" && !explicitPort:
		return "", 0, fmt.Errorf("new workspace %q needs --port", name)
	}

	if port == DefaultPort && name != "default" {
		return "", 0, fmt.Errorf("port %d belongs to the default workspace", port)
	}
	claim := filepath.Join(root, ".ports", strconv.Itoa(port))
	created, err := reserve(claim, name)
	if err != nil {
		return "", 0, fmt.Errorf("reserve port %d for workspace %q: %w", port, name, err)
	}
	if _, err := reserve(record, strconv.Itoa(port)); err != nil {
		if created {
			err = errors.Join(err, os.Remove(claim))
		}
		return "", 0, err
	}
	return filepath.Join(dir, "truss"), port, nil
}

// reserve publishes a complete private record exclusively. An existing claim
// for the same owner is idempotent.
func reserve(path, value string) (bool, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, err
	}
	tmp, err := os.CreateTemp(dir, ".reservation-*")
	if err != nil {
		return false, err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, writeErr := fmt.Fprintln(tmp, value)
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return false, err
	}
	err = os.Link(tmp.Name(), path)
	if err == nil {
		return true, nil
	}
	if !errors.Is(err, os.ErrExist) {
		return false, err
	}
	prior, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(string(prior)) != value {
		return false, fmt.Errorf("already reserved for %q", strings.TrimSpace(string(prior)))
	}
	return false, nil
}
