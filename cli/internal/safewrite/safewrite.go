// Package safewrite changes files in a project or a global DDx folder without
// ever destroying content. Whatever it replaces or removes is first moved
// aside, then copied to a backup folder outside the project. It never asks git.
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
	"syscall"
	"time"

	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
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
	saved  int
}

type root struct{ given, real string }

const asidePrefix = ".ddx-aside-"

var lockWait = 10 * time.Second

// atStep is called between the steps of a replacement. Tests stop there.
var atStep = func(string) {}

// New returns a Writer for the given folders. Each is resolved here, once;
// below it no link is followed. The caller may only Preview until Lock.
func New(folders ...string) (*Writer, error) {
	w := &Writer{}
	for _, folder := range folders {
		given, err := filepath.Abs(folder)
		if err != nil {
			return nil, err
		}
		real, err := resolve(given)
		if err != nil {
			return nil, fmt.Errorf("resolving %s: %w", folder, err)
		}
		w.roots = append(w.roots, root{given, real})
	}
	return w, nil
}

// resolve follows links in path, which may not exist yet.
func resolve(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if !errors.Is(err, fs.ErrNotExist) || filepath.Dir(path) == path {
		return real, err
	}
	parent, err := resolve(filepath.Dir(path))
	return filepath.Join(parent, filepath.Base(path)), err
}

// Lock keeps other ddx runs out of the same folders until Close.
func (w *Writer) Lock() error {
	var names []string
	for _, r := range w.roots {
		sum := sha256.Sum256([]byte(strings.ToLower(r.real)))
		names = append(names, fmt.Sprintf("%x.lock", sum[:12]))
	}
	slices.Sort(names) // one order for every run, so two runs cannot deadlock
	dir := ddxroot.DataDir("locks")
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
	parts := strings.Split(rel, string(filepath.Separator))
	if slices.ContainsFunc(parts, func(p string) bool { return strings.EqualFold(p, ".git") }) {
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

// Write checks every file, lists the changes, then makes them one by one. If
// one fails its original is put back and Write stops.
func (w *Writer) Write(files []File) (err error) {
	defer func() {
		if w.saved > 0 && w.Notice != nil {
			fmt.Fprintf(w.Notice, "Backed up %d file(s) to %s\n", w.saved, w.backup)
		}
		_ = os.Remove(w.backup) // only when empty
	}()
	if w.locks == nil {
		return errors.New("safewrite: Write needs Lock")
	}
	if _, _, err := w.plan(files); err != nil {
		return fmt.Errorf("nothing was changed: %w", err)
	}
	if err := w.recover(files); err != nil {
		return err
	}
	todo, notes, err := w.plan(files)
	if err != nil {
		return fmt.Errorf("nothing was changed: %w", err)
	}
	w.list(todo, notes)
	if slices.ContainsFunc(notes, func(n string) bool { return n != "new" }) {
		if err := w.makeBackupFolder(); err != nil {
			return fmt.Errorf("nothing was changed: %w", err)
		}
	}
	for i, f := range todo {
		if err := w.change(f); err != nil {
			return fmt.Errorf("changing %s (%d of %d files were done): %w", f.Path, i, len(todo), err)
		}
	}
	return nil
}

// recover deals with what a killed run left next to files: an original whose
// replacement never arrived goes back, everything else goes to the backup.
func (w *Writer) recover(files []File) error {
	seen := map[string]bool{}
	for _, f := range files {
		real, _, err := w.locate(f.Path)
		if err != nil {
			return err
		}
		dir := filepath.Dir(real)
		if seen[dir] {
			continue
		}
		seen[dir] = true
		asides, _ := filepath.Glob(filepath.Join(escapeGlob(dir), asidePrefix+"*"))
		for _, aside := range asides {
			if info, err := os.Lstat(aside); err != nil || !info.IsDir() {
				continue
			}
			entries, err := os.ReadDir(aside)
			if err != nil {
				return err
			}
			for _, entry := range entries {
				name, old := strings.CutPrefix(entry.Name(), "old-")
				left, target := filepath.Join(aside, entry.Name()), filepath.Join(dir, name)
				if old && moveNew(left, target) == nil {
					continue
				}
				if err := w.save(left, target); err != nil {
					return fmt.Errorf("backing up %s, left by an earlier run: %w", left, err)
				}
			}
			if err := os.Remove(aside); err != nil {
				return err
			}
		}
	}
	return nil
}

func escapeGlob(path string) string {
	if runtime.GOOS == "windows" {
		return path
	}
	return strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`).Replace(path)
}

// change makes one change. A kill at any point leaves the old content in place
// or next to it, where recover finds it.
func (w *Writer) change(f File) error {
	target, info, err := w.check(f) // again: time has passed since the plan
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	aside := filepath.Join(filepath.Dir(target), asidePrefix+rand.Text()[:12])
	if err := os.Mkdir(aside, 0o700); err != nil {
		return err
	}
	defer func() { _ = os.Remove(aside) }() // only when empty
	oldPath, newPath := filepath.Join(aside, "old-"+filepath.Base(target)), filepath.Join(aside, "new-"+filepath.Base(target))

	atStep("start")
	if !f.Remove {
		if err := writeNew(newPath, f, info); err != nil {
			_ = os.Remove(newPath)
			return err
		}
	}
	atStep("new file written")
	if err := os.Rename(target, oldPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		_ = os.Remove(newPath)
		return err
	}
	atStep("old file set aside")
	if !f.Remove {
		if err := moveNew(newPath, target); err != nil {
			_ = os.Remove(newPath)
			return errors.Join(err, putBack(oldPath, target))
		}
	}
	atStep("new file in place")
	if err := w.save(oldPath, target); err != nil && !errors.Is(err, fs.ErrNotExist) {
		if !f.Remove {
			// Take our file out again, unless someone has edited it since.
			if moveErr := os.Rename(target, newPath); moveErr != nil {
				return errors.Join(err, moveErr)
			}
			got, statErr := os.Lstat(newPath)
			ours := false
			if statErr == nil {
				ours, _ = matches(newPath, got, f)
			}
			if ours {
				_ = os.Remove(newPath)
			} else {
				err = fmt.Errorf("%w; an edit made meanwhile is in %s", err, newPath)
			}
		}
		return errors.Join(fmt.Errorf("the backup failed: %w", err), putBack(oldPath, target))
	}
	atStep("old file deleted")
	return nil
}

func writeNew(path string, f File, current fs.FileInfo) error {
	if f.Link != "" {
		return os.Symlink(f.Link, path)
	}
	mode := fs.FileMode(0o666)
	if f.Mode&0o111 != 0 {
		mode = 0o777
	}
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = out.Write(f.Data)
	if current != nil && current.Mode().IsRegular() { // keep who may read and write it
		keep := current.Mode().Perm()
		if f.Mode != 0 {
			keep &^= 0o111
			if f.Mode&0o111 != 0 {
				keep |= keep >> 2 & 0o111
			}
		}
		err = errors.Join(err, out.Chmod(keep), out.Sync())
	}
	return errors.Join(err, out.Close())
}

// moveNew moves src to dst and fails if dst exists.
func moveNew(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if info.Mode().IsRegular() && os.Link(src, dst) == nil { // refuses an existing dst
		return os.Remove(src)
	}
	if _, err := os.Lstat(dst); !errors.Is(err, fs.ErrNotExist) {
		return &fs.PathError{Op: "move", Path: dst, Err: fs.ErrExist}
	}
	return os.Rename(src, dst)
}

// putBack returns an original to its place. If something new stands there, the
// original stays aside and the error names it.
func putBack(oldPath, target string) error {
	err := moveNew(oldPath, target)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return fmt.Errorf("the original is in %s: %w", oldPath, err)
}

func (w *Writer) makeBackupFolder() error {
	if w.backup != "" {
		return nil
	}
	base := ddxroot.DataDir("backups")
	if err := os.MkdirAll(base, 0o700); err != nil {
		return err
	}
	dir := filepath.Join(base, time.Now().UTC().Format("20060102T150405Z")+"-"+rand.Text()[:8])
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	w.backup = dir
	return nil
}

// save copies src to the backup under the name of target, compares the copy,
// and only then deletes src.
func (w *Writer) save(src, target string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if err := w.makeBackupFolder(); err != nil {
		return err
	}
	volume := filepath.VolumeName(target)
	dst := filepath.Join(w.backup, strings.Trim(volume, `\:`), strings.TrimPrefix(target, volume))
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	for base, n := dst, 1; ; n++ { // a recovered copy may have the name already
		if _, err := os.Lstat(dst); errors.Is(err, fs.ErrNotExist) {
			break
		}
		dst = fmt.Sprintf("%s.%d", base, n)
	}
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		link, err := os.Readlink(src)
		if err != nil {
			return err
		}
		if err := os.Symlink(link, dst); err != nil {
			return err
		}
	case info.Mode().IsRegular():
		data, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		_, err = out.Write(data)
		if err := errors.Join(err, out.Chmod(info.Mode().Perm()|0o400), out.Sync(), out.Close()); err != nil {
			return err
		}
		before, err1 := os.ReadFile(src)
		after, err2 := os.ReadFile(dst)
		if err1 != nil || err2 != nil || !bytes.Equal(before, after) {
			return errors.Join(fmt.Errorf("the copy %s does not match", dst), err1, err2)
		}
	default:
		return fmt.Errorf("%s is not a file: %w", target, syscall.EISDIR)
	}
	atStep("backup checked")
	w.saved++
	return os.Remove(src)
}
