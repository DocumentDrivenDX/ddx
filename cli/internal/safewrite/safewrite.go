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
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
	gitpkg "github.com/DocumentDrivenDX/ddx/internal/git"
	"github.com/DocumentDrivenDX/ddx/internal/jsonl"
)

// File is one wanted change: a regular file, a link, or a removal.
type File struct {
	Path   string
	Data   []byte
	Mode   fs.FileMode // only the execute bits count; 0 keeps the current ones
	Link   string      // when set, Path becomes a link to this target
	Remove bool
}

// Writer changes files below its roots. It holds one lock per root.
type Writer struct {
	Out    io.Writer // receives the list of changes; nil for none
	Notice io.Writer // names the backup folder, also when Out is nil

	roots  []root
	locks  []*os.File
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

// New returns a Writer for the given folders. Each is resolved here, once;
// below it no link is followed. The caller may only Preview until Lock.
func New(folders ...string) (*Writer, error) {
	w := &Writer{}
	return w, w.Allow(folders...)
}

// Allow adds folders that the Writer may change. Lock does not cover folders
// that are added after it.
func (w *Writer) Allow(folders ...string) error {
	for _, folder := range folders {
		given, err := filepath.Abs(folder)
		if err != nil {
			return err
		}
		real, err := resolve(given)
		if err != nil {
			return fmt.Errorf("resolving %s: %w", folder, err)
		}
		r := root{given: given, real: real}
		if inGit(real) {
			r.refused = fmt.Errorf("%s belongs to git", real)
		} else if repo := gitpkg.RepositoryRoot(real); repo != "" {
			if own, err := resolve(gitpkg.RepositoryRoot(given)); err != nil || own != repo {
				r.refused = fmt.Errorf("%s leads through a link into another checkout, %s", given, repo)
			}
		}
		w.roots = append(w.roots, r)
	}
	return nil
}

// resolve follows links in path, which may not exist yet.
func resolve(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if !errors.Is(err, fs.ErrNotExist) || filepath.Dir(path) == path {
		return real, err
	}
	if _, lstatErr := os.Lstat(path); lstatErr == nil {
		return "", err // a link to nothing
	}
	parent, err := resolve(filepath.Dir(path))
	return filepath.Join(parent, filepath.Base(path)), err
}

// inGit reports whether path has a .git folder in it.
func inGit(path string) bool {
	return slices.ContainsFunc(strings.Split(path, string(filepath.Separator)), func(p string) bool {
		return strings.EqualFold(p, ".git")
	})
}

// LockDir returns the folder of the lock files. It does not follow
// XDG_DATA_HOME: two runs with different settings must share a lock.
func LockDir() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "ddx", "locks"), err
}

// checkOwnFolder refuses a backup or lock folder where it would end up in git
// or in the project.
func (w *Writer) checkOwnFolder(dir, hint string) error {
	real, err := resolve(dir)
	if err != nil {
		return fmt.Errorf("resolving %s: %w", dir, err)
	}
	if inGit(real) {
		return fmt.Errorf("refusing to use %s: it belongs to git%s", dir, hint)
	}
	for _, r := range w.roots {
		if rel, err := filepath.Rel(r.real, real); err == nil && filepath.IsLocal(rel) {
			return fmt.Errorf("refusing to use %s: it is inside %s, which this command changes%s", dir, r.given, hint)
		}
	}
	return nil
}

// Lock keeps other ddx runs out of the same folders until Close. Take it before
// reading anything that the new content depends on.
func (w *Writer) Lock() error {
	dir, err := LockDir()
	if err != nil {
		return err
	}
	if err := w.checkOwnFolder(dir, ""); err != nil {
		return err
	}
	if err := w.checkOwnFolder(ddxroot.DataDir("backups"), "; set XDG_DATA_HOME to a folder elsewhere"); err != nil {
		return err
	}
	var names []string
	for _, r := range w.roots {
		sum := sha256.Sum256([]byte(strings.ToLower(r.real)))
		names = append(names, fmt.Sprintf("%x.lock", sum[:12]))
	}
	slices.Sort(names) // one order for every run, so two runs cannot deadlock
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	deadline := time.Now().Add(lockWait)
	for _, name := range slices.Compact(names) {
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			w.Close()
			return err
		}
		w.locks = append(w.locks, f)
		for {
			held, err := jsonl.TryLock(f)
			if err == nil && !held {
				break
			}
			if err != nil || time.Now().After(deadline) {
				w.Close()
				return errors.Join(fmt.Errorf("another ddx command is changing files in %s; try again when it is done", w.roots[0].given), err)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	return nil
}

// Close releases the locks.
func (w *Writer) Close() {
	for _, f := range w.locks {
		_ = f.Close()
	}
	w.locks = nil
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

// matches reports whether what is at path already is f.
func matches(path string, info fs.FileInfo, f File) (bool, error) {
	if info.Mode()&fs.ModeSymlink != 0 || f.Link != "" {
		target, err := os.Readlink(path)
		return err == nil && f.Link != "" && target == f.Link, nil
	}
	if f.Mode != 0 && runtime.GOOS != "windows" && (info.Mode()&0o111 != 0) != (f.Mode&0o111 != 0) {
		return false, nil
	}
	data, err := os.ReadFile(path)
	return err == nil && bytes.Equal(data, f.Data), err
}

// plan drops what is already in place. It changes nothing.
func (w *Writer) plan(files []File) (todo []File, notes []string, err error) {
	last := map[string]int{} // a path given twice: the last write wins
	for i, f := range files {
		if _, written := last[f.Path]; !f.Remove || !written {
			last[f.Path] = i
		}
	}
	var wanted []fs.FileInfo // what stands at the paths that will be written
	for i, f := range files {
		if f.Remove || last[f.Path] != i {
			continue
		}
		real, info, err := w.check(f)
		if err != nil {
			return nil, nil, err
		}
		note := "new"
		if info != nil {
			wanted = append(wanted, info)
			same, err := matches(real, info, f)
			if err != nil {
				return nil, nil, fmt.Errorf("reading %s: %w", f.Path, err)
			}
			if same {
				continue
			}
			note = "replace"
		}
		todo, notes = append(todo, f), append(notes, note)
	}
	for i, f := range files {
		if !f.Remove || last[f.Path] != i {
			continue
		}
		_, info, err := w.check(f)
		if err != nil {
			return nil, nil, err
		}
		// On a disk that ignores case, an old name may be the new file.
		if info == nil || slices.ContainsFunc(wanted, func(o fs.FileInfo) bool { return os.SameFile(o, info) }) {
			continue
		}
		todo, notes = append(todo, f), append(notes, "remove")
	}
	return todo, notes, nil
}

// Preview lists what Write would change. It writes nothing.
func (w *Writer) Preview(files []File) error {
	todo, notes, err := w.plan(files)
	if err == nil {
		w.list(todo, notes)
	}
	return err
}

func (w *Writer) list(todo []File, notes []string) {
	if w.Out == nil {
		return
	}
	if len(todo) == 0 {
		fmt.Fprintln(w.Out, "No files to change.")
		return
	}
	fmt.Fprintln(w.Out, "Files to change (ddx does not commit them):")
	for i, f := range todo {
		name := f.Path
		if rel, err := filepath.Rel(w.roots[0].given, f.Path); err == nil && filepath.IsLocal(rel) {
			name = rel
		}
		fmt.Fprintf(w.Out, "  %-8s %s\n", notes[i], name)
	}
}

// Write checks every file, lists the changes, then makes them one by one. It
// stops at the first that fails.
func (w *Writer) Write(files []File) error {
	if w.locks == nil {
		return errors.New("safewrite: Write needs Lock")
	}
	todo, notes, err := w.plan(files)
	if err != nil {
		return fmt.Errorf("nothing was changed: %w", err)
	}
	w.list(todo, notes)
	for i, f := range todo {
		if err := w.change(f); err != nil {
			return fmt.Errorf("changing %s (%d of %d files were done): %w", f.Path, i, len(todo), err)
		}
	}
	return nil
}

// change makes one change.
func (w *Writer) change(f File) error {
	target, info, err := w.check(f) // again: time has passed since the plan
	if err != nil {
		return err
	}
	var old File // what the backup holds
	if info != nil {
		if old, err = w.save(target, info); err != nil {
			return fmt.Errorf("the backup failed, the file was left alone: %w", err)
		}
	}
	if f.Remove {
		if err := unchanged(target, info, old); err != nil {
			return err
		}
		return os.Remove(target)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if info == nil && f.Link != "" {
		return os.Symlink(f.Link, target) // fails if the path exists
	}
	temp := filepath.Join(filepath.Dir(target), ".ddx-new-"+rand.Text())
	if err := create(temp, f, newMode(f, info)); err != nil {
		return err
	}
	defer func() { _ = os.Remove(temp) }() // gone already unless a step failed
	atStep("new file written")
	if info == nil {
		// A link fails if the path exists. Some disks have none; there a kill
		// can leave a part of a new file.
		if err := os.Link(temp, target); err == nil || errors.Is(err, fs.ErrExist) {
			return err
		}
		return create(target, f, newMode(f, nil))
	}
	if err := unchanged(target, info, old); err != nil {
		return err
	}
	if err := os.Rename(temp, target); err != nil {
		return err
	}
	atStep("new file in place")
	return nil
}

// unchanged fails if target is no longer what was backed up.
func unchanged(target string, before fs.FileInfo, old File) error {
	now, err := os.Lstat(target)
	same := err == nil && now.Mode() == before.Mode()
	if same {
		same, err = matches(target, now, old)
	}
	if err != nil || !same {
		return errors.Join(errors.New("it changed while ddx was working, so it was left alone; run the command again"), err)
	}
	return nil
}

// newMode keeps who may read and write the current file. Only the execute bits
// follow the new one.
func newMode(f File, current fs.FileInfo) fs.FileMode {
	if current == nil || !current.Mode().IsRegular() {
		return 0
	}
	keep := current.Mode().Perm()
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
func (w *Writer) save(target string, info fs.FileInfo) (old File, err error) {
	if info.Mode()&fs.ModeSymlink != 0 {
		old.Link, err = os.Readlink(target)
	} else {
		old.Data, err = os.ReadFile(target)
	}
	if err != nil {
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
	if err := create(partial, old, info.Mode().Perm()|0o400); err != nil {
		return old, err
	}
	atStep("backup written")
	copied, err := os.Lstat(partial)
	same := false
	if err == nil {
		same, err = matches(partial, copied, File{Data: old.Data, Link: old.Link})
	}
	if err == nil && !same {
		err = errors.New("the copy does not match")
	}
	if err == nil {
		err = os.Rename(partial, dst)
	}
	if err != nil {
		_ = os.Remove(partial)
		return old, err
	}
	if !w.told && w.Notice != nil {
		fmt.Fprintf(w.Notice, "Old files are backed up in %s\nOnly you can read them. They stay there until you delete them.\n", w.backup)
	}
	w.told = true
	atStep("backup checked")
	return old, nil
}
