// Package safewrite changes files in a project or a global DDx folder without
// destroying what was there. It copies the old content to a backup outside the
// project and checks the copy. Then it puts the new file in place with one
// rename, so a kill at any point leaves the old or the new file. It never asks
// git.
//
// It guards against a user's mistakes, a second ddx and a kill or full disk. It
// does not guard against a program that writes to a file while it is being
// replaced, or a hostile process that swaps folders during the run.
package safewrite

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
	gitpkg "github.com/DocumentDrivenDX/ddx/internal/git"
)

// File is one wanted change: a regular file, a link, or a removal.
type File struct {
	Path         string
	Data         []byte
	Mode         fs.FileMode // only the execute bits count; 0 keeps the current ones
	Link         string      // when set, Path becomes a link to this target
	Remove       bool
	PruneEmptyTo string // optional ancestor to keep when pruning empty parents after removal
}

// Writer changes files below its roots, while it holds the one lock of this user.
type Writer struct {
	Out    io.Writer // receives the list of changes; nil for none
	Notice io.Writer // names the backup folder, also when Out is nil

	roots  []root
	lock   *os.File
	backup string // this run's backup folder, once created
	told   bool   // Notice has named it
}

type root struct {
	given, real string
	refused     error // why nothing below it may be changed
}

var lockWait = 30 * time.Second

// atStep is called between the steps of a replacement. Tests stop there.
var atStep = func(string) {}

// New returns a Writer for a project, which may be "", and for folders that ddx
// derives itself, such as ~/.agents/skills. Each is resolved here, once; below
// it no link is followed. The project may be reached through a link. A derived
// folder may not lead into another checkout. Only Preview works until Lock.
func New(project string, derived ...string) (*Writer, error) {
	w := &Writer{}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	for i, folder := range append([]string{project}, derived...) {
		if folder == "" {
			continue
		}
		given, err := filepath.Abs(folder)
		if err != nil {
			return nil, err
		}
		real, err := resolve(given)
		if err != nil {
			return nil, fmt.Errorf("resolving %s: %w", folder, err)
		}
		// own is where the folder is when no link leads out of its checkout.
		own, err := resolve(gitpkg.RepositoryRoot(given))
		for _, base := range []string{filepath.Dir(ddxroot.DataDir("")), home} {
			if rel, relErr := filepath.Rel(base, given); i > 0 && relErr == nil && filepath.IsLocal(rel) {
				own, err = resolve(base)
				own = gitpkg.RepositoryRoot(filepath.Join(own, rel))
			}
		}
		r := root{given: given, real: real}
		if repo := gitpkg.RepositoryRoot(real); inGit(real) {
			r.refused = fmt.Errorf("%s belongs to git", real)
		} else if repo != "" && (err != nil || own != repo) {
			r.refused = fmt.Errorf("%s leads through a link into another checkout, %s", given, repo)
		}
		w.roots = append(w.roots, r)
	}
	return w, nil
}

// resolve follows links in path, which may not exist yet.
func resolve(path string) (string, error) {
	var missing error
	for range 5 {
		real, err := filepath.EvalSymlinks(path)
		if !errors.Is(err, fs.ErrNotExist) || filepath.Dir(path) == path {
			return real, err
		}
		atStep("path missing")
		info, lstatErr := os.Lstat(path)
		if lstatErr != nil {
			parent, err := resolve(filepath.Dir(path))
			return filepath.Join(parent, filepath.Base(path)), err
		}
		missing = err
		if info.Mode()&fs.ModeSymlink != 0 {
			break // a link to nothing
		}
		// Another run has just created it. Look again.
	}
	return "", missing
}

// inGit reports whether path has a .git folder in it.
func inGit(path string) bool {
	return slices.ContainsFunc(strings.Split(path, string(filepath.Separator)), func(p string) bool {
		return strings.EqualFold(p, ".git")
	})
}

// LockFile returns the one lock of this user. It does not follow XDG_DATA_HOME:
// two runs with different settings must share it.
func LockFile() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "ddx", "write.lock"), err
}

// checkStorage refuses a lock or backup folder in git or in a folder that this
// run changes, and a lock that is not a regular file.
func (w *Writer) checkStorage() error {
	lock, err := LockFile()
	if err != nil {
		return err
	}
	if info, err := os.Lstat(lock); err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("refusing to use the lock %s: it is not a regular file", lock)
	}
	for path, hint := range map[string]string{lock: "", ddxroot.DataDir("backups"): "; set XDG_DATA_HOME to a folder elsewhere"} {
		real, err := resolve(path)
		if err != nil {
			return fmt.Errorf("resolving %s: %w", path, err)
		}
		if inGit(real) {
			return fmt.Errorf("refusing to use %s: it belongs to git%s", path, hint)
		}
		for _, r := range w.roots {
			in, err1 := filepath.Rel(r.real, real)
			out, err2 := filepath.Rel(real, r.real)
			if err1 == nil && filepath.IsLocal(in) || err2 == nil && filepath.IsLocal(out) {
				return fmt.Errorf("refusing to use %s: this command changes %s%s", path, r.given, hint)
			}
		}
	}
	return nil
}

// Lock keeps every other ddx write of this user out until Close. Take it before
// reading anything that the new content depends on, but after downloads.
func (w *Writer) Lock() error {
	if err := w.checkStorage(); err != nil {
		return err
	}
	path, err := LockFile()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	// Neither call follows a link, and the second never creates a file.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if errors.Is(err, fs.ErrExist) {
		f, err = os.OpenFile(path, os.O_RDWR|NoFollow, 0)
	}
	if err != nil {
		return err
	}
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		_ = f.Close()
		return errors.Join(fmt.Errorf("refusing to use the lock %s: it is not a regular file", path), err)
	}
	for deadline := time.Now().Add(lockWait); ; time.Sleep(50 * time.Millisecond) {
		held, err := TryLock(f)
		if err == nil && !held {
			w.lock = f
			return nil
		}
		if err != nil || time.Now().After(deadline) {
			_ = f.Close()
			return errors.Join(errors.New("another ddx command is changing files; try again when it is done"), err)
		}
	}
}

// Close releases the lock.
func (w *Writer) Close() {
	if w.lock != nil {
		_ = w.lock.Close()
		w.lock = nil
	}
}

// locate maps a path to its real location and checks every part below the
// root. It returns nil info when nothing is there yet.
func (w *Writer) locate(path string) (real string, info fs.FileInfo, err error) {
	refuse := func(format string, args ...any) (string, fs.FileInfo, error) {
		return "", nil, fmt.Errorf("refusing to change "+path+": "+format, args...)
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return "", nil, err
	}
	var best root
	rel := ""
	for _, r := range w.roots {
		for _, name := range []string{r.given, r.real} {
			below, err := filepath.Rel(name, path)
			if err == nil && filepath.IsLocal(below) && below != "." && (rel == "" || len(below) < len(rel)) {
				best, rel = r, below
			}
		}
	}
	if rel == "" {
		return refuse("it is outside the folders this command may change")
	}
	if best.refused != nil {
		return refuse("%w", best.refused)
	}
	parts := strings.Split(rel, string(filepath.Separator))
	if inGit(rel) {
		return refuse("it belongs to git")
	}
	real = filepath.Join(best.real, rel)
	at := best.real
	for i, part := range parts {
		at = filepath.Join(at, part)
		info, err = os.Lstat(at)
		if errors.Is(err, fs.ErrNotExist) {
			return real, nil, nil
		}
		if err != nil {
			return refuse("%w", err)
		}
		if i == len(parts)-1 {
			break
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return refuse("%s is a link", at)
		}
		if !info.IsDir() {
			return refuse("%s is a file where a folder is needed", at)
		}
		if _, err := os.Lstat(filepath.Join(at, ".git")); err == nil {
			return refuse("%s is another repository", at)
		}
	}
	return real, info, nil
}

// check locates f and refuses anything but a plain file in its place. A link
// may only be replaced by a link.
func (w *Writer) check(f File) (real string, info fs.FileInfo, err error) {
	real, info, err = w.locate(f.Path)
	switch {
	case err != nil || info == nil || info.Mode().IsRegular():
	case info.IsDir():
		err = fmt.Errorf("refusing to change %s: a folder stands there; move it away first", f.Path)
	case info.Mode()&fs.ModeSymlink == 0 || f.Link == "":
		err = fmt.Errorf("refusing to change %s: it is a link or a special file", f.Path)
	}
	return real, info, err
}

// CheckRemove reports why path could not be removed, or nil.
func (w *Writer) CheckRemove(path string) error {
	_, _, err := w.check(File{Path: path})
	return err
}

// snapshot is what stood at a path: a file's bytes or a link's target.
type snapshot struct {
	data []byte
	link string
	mode fs.FileMode
}

func read(path string) (s snapshot, err error) {
	info, err := os.Lstat(path)
	if err != nil {
		return s, err
	}
	if s.mode = info.Mode(); s.mode&fs.ModeSymlink != 0 {
		s.link, err = os.Readlink(path)
	} else {
		s.data, err = os.ReadFile(path)
	}
	return s, err
}

// holds reports whether the content of s is that of f.
func (s snapshot) holds(f File) bool {
	return s.link == f.Link && bytes.Equal(s.data, f.Data)
}

// change is one step of the plan. Note is "new", "replace" or "remove".
type change struct {
	File
	note string
}

// plan drops what is already in place. It changes nothing.
func (w *Writer) plan(files []File) (todo []change, err error) {
	last := map[string]int{} // a path given twice: the last write wins
	for i, f := range files {
		if _, written := last[f.Path]; !f.Remove || !written {
			last[f.Path] = i
		}
	}
	var wanted []fs.FileInfo // what stands at the paths that will be written
	for _, removing := range []bool{false, true} {
		for i, f := range files {
			if f.Remove != removing || last[f.Path] != i {
				continue
			}
			real, info, err := w.check(f)
			if err != nil {
				return nil, err
			}
			switch {
			case removing:
				// On a disk that ignores case, an old name may be the new file.
				if info != nil && !slices.ContainsFunc(wanted, func(o fs.FileInfo) bool { return os.SameFile(o, info) }) {
					todo = append(todo, change{f, "remove"})
				}
			case info == nil:
				todo = append(todo, change{f, "new"})
			default:
				wanted = append(wanted, info)
				old, err := read(real)
				if err != nil {
					return nil, fmt.Errorf("reading %s: %w", f.Path, err)
				}
				sameMode := f.Link != "" || f.Mode == 0 || runtime.GOOS == "windows" || (old.mode&0o111 != 0) == (f.Mode&0o111 != 0)
				if !sameMode || !old.holds(f) {
					todo = append(todo, change{f, "replace"})
				}
			}
		}
	}
	return todo, nil
}

// Preview lists what Write would change. It writes nothing.
func (w *Writer) Preview(files []File) error {
	if err := w.checkStorage(); err != nil {
		return err
	}
	todo, err := w.plan(files)
	if err == nil {
		w.list(todo)
	}
	return err
}

func (w *Writer) list(todo []change) {
	if w.Out == nil {
		return
	}
	if len(todo) == 0 {
		fmt.Fprintln(w.Out, "No files to change.")
		return
	}
	fmt.Fprintln(w.Out, "Files to change (ddx does not commit them):")
	for _, c := range todo {
		name := c.Path
		if rel, err := filepath.Rel(w.roots[0].given, c.Path); err == nil && filepath.IsLocal(rel) {
			name = rel
		}
		fmt.Fprintf(w.Out, "  %-8s %s\n", c.note, name)
	}
}

// Write checks every file, lists the changes, then makes them one by one. It
// stops at the first that fails.
func (w *Writer) Write(files []File) error {
	if w.lock == nil {
		return errors.New("safewrite: Write needs Lock")
	}
	todo, err := w.plan(files)
	if err != nil {
		return fmt.Errorf("nothing was changed: %w", err)
	}
	w.list(todo)
	for i, c := range todo {
		if err := w.apply(c.File); err != nil {
			return fmt.Errorf("changing %s (%d of %d files were done): %w", c.Path, i, len(todo), err)
		}
	}
	return nil
}

// apply makes one change.
func (w *Writer) apply(f File) error {
	target, info, err := w.check(f) // again: time has passed since the plan
	if err != nil {
		return err
	}
	var old snapshot
	if info != nil {
		if old, err = w.save(target); err != nil {
			return fmt.Errorf("the backup failed, the file was left alone: %w", err)
		}
	}
	if f.Remove {
		if err := unchanged(target, old); err != nil {
			return err
		}
		if err := os.Remove(target); err != nil {
			return err
		}
		return pruneEmptyParents(target, f)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if info == nil && f.Link != "" {
		return os.Symlink(f.Link, target) // fails if the path exists
	}
	temp := filepath.Join(filepath.Dir(target), ".ddx-new-"+rand.Text())
	if err := create(temp, f, newMode(f, old.mode)); err != nil {
		return err
	}
	defer func() { _ = os.Remove(temp) }() // gone already unless a step failed
	atStep("new file written")
	if info == nil {
		return os.Link(temp, target) // fails if the path exists
	}
	if err := unchanged(target, old); err != nil {
		return err
	}
	if err := os.Rename(temp, target); err != nil {
		return err
	}
	atStep("new file in place")
	return nil
}

// pruneEmptyParents removes directories emptied by this removal. It stops at
// the first nonempty directory or at the caller's boundary, whichever comes first.
func pruneEmptyParents(target string, f File) error {
	if f.PruneEmptyTo == "" {
		return nil
	}
	rel, err := filepath.Rel(f.PruneEmptyTo, f.Path)
	if err != nil || !filepath.IsLocal(rel) {
		return nil
	}
	for parent := filepath.Dir(target); filepath.Dir(rel) != "."; parent, rel = filepath.Dir(parent), filepath.Dir(rel) {
		info, err := os.Lstat(parent)
		if err != nil || !info.IsDir() {
			return err
		}
		if err := os.Remove(parent); err != nil {
			if errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, fs.ErrExist) {
				return nil
			}
			return err
		}
	}
	return nil
}

// unchanged fails if target is no longer what was backed up.
func unchanged(target string, old snapshot) error {
	now, err := read(target)
	if err != nil || now.mode != old.mode || !now.holds(File{Data: old.data, Link: old.link}) {
		return errors.Join(errors.New("it changed while ddx was working, so it was left alone; run the command again"), err)
	}
	return nil
}

// newMode keeps who may read and write the current file. Only the execute bits
// follow the new one.
func newMode(f File, current fs.FileMode) fs.FileMode {
	if current == 0 || !current.IsRegular() {
		return 0
	}
	keep := current.Perm()
	if f.Mode != 0 {
		keep &^= 0o111
		if f.Mode&0o111 != 0 {
			keep |= keep >> 2 & 0o111
		}
	}
	return keep
}

// create writes f to a path that must not exist, and takes it away again if
// that fails. Mode 0 gives a new file the usual permissions.
func create(path string, f File, mode fs.FileMode) error {
	if f.Link != "" {
		return os.Symlink(f.Link, path)
	}
	initial := fs.FileMode(0o666)
	if f.Mode&0o111 != 0 {
		initial = 0o777
	}
	if mode != 0 {
		initial = 0o600
	}
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, initial)
	if err != nil {
		return err
	}
	_, err = out.Write(f.Data)
	if mode != 0 {
		err = errors.Join(err, out.Chmod(mode))
	}
	if err = errors.Join(err, out.Sync(), out.Close()); err != nil {
		_ = os.Remove(path)
	}
	return err
}

// save copies what is at target to the backup and returns what it copied. The
// copy gets its final name only after it was compared with the original.
func (w *Writer) save(target string) (old snapshot, err error) {
	if old, err = read(target); err != nil {
		return old, err
	}
	if w.backup == "" {
		base := ddxroot.DataDir("backups")
		if err := os.MkdirAll(base, 0o700); err != nil {
			return old, err
		}
		dir := filepath.Join(base, time.Now().UTC().Format("20060102T150405Z")+"-"+rand.Text()[:8])
		if err := os.Mkdir(dir, 0o700); err != nil {
			return old, err
		}
		w.backup = dir
	}
	volume := filepath.VolumeName(target)
	dst := filepath.Join(w.backup, strings.Trim(volume, `\:`), strings.TrimPrefix(target, volume))
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return old, err
	}
	if _, err := os.Lstat(dst); !errors.Is(err, fs.ErrNotExist) {
		return old, errors.Join(fmt.Errorf("%s is already there", dst), err)
	}
	partial := filepath.Join(filepath.Dir(dst), "partial-"+rand.Text())
	f := File{Data: old.data, Link: old.link}
	if err := create(partial, f, old.mode.Perm()|0o400); err != nil {
		return old, err
	}
	defer func() { _ = os.Remove(partial) }() // gone already unless a step failed
	atStep("backup written")
	if copied, err := read(partial); err != nil || !copied.holds(f) {
		return old, errors.Join(errors.New("the copy does not match"), err)
	}
	if err := os.Rename(partial, dst); err != nil {
		return old, err
	}
	if !w.told && w.Notice != nil {
		fmt.Fprintf(w.Notice, "Old files are backed up in %s\nOnly you can read them. They stay there until you delete them.\n", w.backup)
	}
	w.told = true
	atStep("backup checked")
	return old, nil
}
