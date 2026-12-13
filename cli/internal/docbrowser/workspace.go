package docbrowser

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/DocumentDrivenDX/ddx/internal/docgraph"
)

var ErrWorkspaceState = errors.New("workspace state is unavailable")

type WorkspacePlan struct {
	Dir, name, root string
	Port            int
}

// PrepareWorkspace checks the saved origin without reserving it. Reserve may
// be called only after listening succeeds.
func PrepareWorkspace(name string, port int, explicitPort bool) (WorkspacePlan, error) {
	if !docgraph.ValidProjectName(name) || len(name) > 128 {
		return WorkspacePlan{}, fmt.Errorf("invalid document browser workspace %q", name)
	}
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return WorkspacePlan{}, fmt.Errorf("%w: %w", ErrWorkspaceState, err)
		}
		state = filepath.Join(home, ".local", "state")
	}
	if !filepath.IsAbs(state) {
		return WorkspacePlan{}, fmt.Errorf("%w: XDG_STATE_HOME must be an absolute path", ErrWorkspaceState)
	}

	root := filepath.Join(state, "ddx", "doc-browser")
	dir := filepath.Join(root, name)
	record := filepath.Join(dir, "port")
	saved, err := os.ReadFile(record)
	switch {
	case err == nil:
		bound, err := strconv.Atoi(strings.TrimSpace(string(saved)))
		if err != nil || bound < 1 || bound > 65535 {
			return WorkspacePlan{}, fmt.Errorf("invalid saved port for workspace %q", name)
		}
		if explicitPort && bound != port {
			return WorkspacePlan{}, fmt.Errorf("workspace %q is tied to 127.0.0.1:%d", name, bound)
		}
		port = bound
	case !errors.Is(err, os.ErrNotExist):
		return WorkspacePlan{}, fmt.Errorf("%w: %w", ErrWorkspaceState, err)
	case name != "default" && !explicitPort:
		return WorkspacePlan{}, fmt.Errorf("new workspace %q needs --port", name)
	}

	if port == DefaultPort && name != "default" {
		return WorkspacePlan{}, fmt.Errorf("port %d belongs to the default workspace", port)
	}
	return WorkspacePlan{Dir: filepath.Join(dir, "truss"), Port: port, name: name, root: root}, nil
}

// Reserve records the loopback origin once it is actually in use. It returns
// a release function that removes exactly the records this call created; a
// run that fails before the store opens calls it, so a failed start leaves no
// port reservation behind. Releasing repeats safely and never removes a
// record an earlier run left.
func (w WorkspacePlan) Reserve() (func() error, error) {
	claim := filepath.Join(w.root, ".ports", strconv.Itoa(w.Port))
	created, err := reserve(claim, w.name)
	if err != nil {
		return nil, workspaceStateError(fmt.Errorf("reserve port %d for workspace %q: %w", w.Port, w.name, err))
	}
	record := filepath.Join(w.root, w.name, "port")
	recorded, err := reserve(record, strconv.Itoa(w.Port))
	if err != nil {
		if created {
			err = errors.Join(err, os.Remove(claim))
		}
		return nil, workspaceStateError(err)
	}
	return func() error {
		var removals []error
		if recorded {
			removals = append(removals, removeReservation(record))
		}
		if created {
			removals = append(removals, removeReservation(claim))
		}
		return errors.Join(removals...)
	}, nil
}

// removeReservation drops one record this run created. A missing record is
// not an error because releasing may repeat.
func removeReservation(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func workspaceStateError(err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return fmt.Errorf("%w: %w", ErrWorkspaceState, err)
	}
	return err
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
