package registry

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	iofs "io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
	"github.com/DocumentDrivenDX/ddx/internal/safewrite"
)

// Prepared is a fetched package: the exact files it installs, and the record
// to keep of them.
type Prepared struct {
	Entry InstalledEntry
	Files []safewrite.File
	// Roots are folders in the home directory that the package names.
	Roots []string

	base string // relative targets resolve against this folder
}

// InstallPackage downloads a package release and installs it into projectRoot.
func InstallPackage(pkg *Package, projectRoot string) (InstalledEntry, error) {
	p, err := PreparePackage(pkg, projectRoot)
	if err != nil {
		return InstalledEntry{}, err
	}
	return p.install()
}

// InstallPackageFromFS installs a package from src, such as the embedded one.
func InstallPackageFromFS(pkg *Package, src iofs.FS, projectRoot string) (InstalledEntry, error) {
	dir, err := os.MkdirTemp("", "ddx-install-fs-*")
	if err != nil {
		return InstalledEntry{}, fmt.Errorf("creating temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := os.CopyFS(dir, src); err != nil {
		return InstalledEntry{}, fmt.Errorf("unpacking embedded package: %w", err)
	}
	p, err := prepareDir(pkg, dir, projectRoot)
	if err != nil {
		return InstalledEntry{}, err
	}
	return p.install()
}

func (p *Prepared) install() (InstalledEntry, error) {
	w, err := safewrite.New(append([]string{p.base}, p.Roots...)...)
	if err != nil {
		return p.Entry, err
	}
	w.Notice = os.Stderr
	if err := w.Lock(); err != nil {
		return p.Entry, err
	}
	defer w.Close()
	return p.Entry, w.Write(p.Files)
}

// PreparePackage downloads a package release and lists what installing it into
// projectRoot writes. It changes nothing there.
func PreparePackage(pkg *Package, projectRoot string) (*Prepared, error) {
	sourceDir, cleanup, err := fetchPackage(pkg)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	return prepareDir(pkg, sourceDir, projectRoot)
}

// rejectHomeRoot enforces FEAT-015: a plugin must not install its tree into the
// user's home directory.
func rejectHomeRoot(pkg *Package) error {
	if pkg.Install.Root != nil && strings.HasPrefix(pkg.Install.Root.Target, "~") {
		return fmt.Errorf("FEAT-015: Root.Target must be project-relative; got %s in package %s; update the manifest to use a relative path", pkg.Install.Root.Target, pkg.Name)
	}
	return nil
}

// fetchPackage downloads and extracts a package release into a temporary
// directory. The caller runs cleanup when done with sourceDir.
func fetchPackage(pkg *Package) (sourceDir string, cleanup func(), err error) {
	if err := rejectHomeRoot(pkg); err != nil {
		return "", nil, err
	}
	tmpDir, err := os.MkdirTemp("", "ddx-install-"+pkg.Name+"-*")
	if err != nil {
		return "", nil, fmt.Errorf("creating temp dir: %w", err)
	}
	tarballURL := githubTarballURL(pkg.Source, pkg.Version)
	extractedDir, err := downloadAndExtract(tarballURL, tmpDir)
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		return "", nil, fmt.Errorf("downloading %s: %w", tarballURL, err)
	}
	return extractedDir, func() { _ = os.RemoveAll(tmpDir) }, nil
}

// prepareDir lists the files that installing the package in sourceDir into
// projectRoot writes. Relative targets are recorded as they are declared.
func prepareDir(pkg *Package, sourceDir, projectRoot string) (*Prepared, error) {
	base, err := filepath.Abs(projectRoot)
	if err != nil {
		return nil, fmt.Errorf("resolving install root: %w", err)
	}
	p := &Prepared{base: base, Entry: InstalledEntry{
		Name: pkg.Name, Version: pkg.Version, Type: pkg.Type, Source: pkg.Source, InstalledAt: time.Now(),
	}}

	manifestPkg, manifestMissing, manifestIssues, manifestErr := LoadPackageManifestWithFallback(sourceDir, pkg)
	switch {
	case manifestErr == nil || (os.IsNotExist(manifestErr) && manifestMissing):
		if manifestPkg != nil {
			pkg = manifestPkg
		}
	case len(manifestIssues) > 0:
		return nil, fmt.Errorf("validating package manifest: %s", JoinValidationIssues(manifestIssues))
	default:
		return nil, fmt.Errorf("loading package manifest: %w", manifestErr)
	}
	if err := rejectHomeRoot(pkg); err != nil {
		return nil, err
	}
	if issues := ValidatePackageStructure(sourceDir, pkg); len(issues) > 0 {
		return nil, fmt.Errorf("validating package structure: %s", JoinValidationIssues(issues))
	}

	rootMapping := InstallMapping{Source: ".", Target: defaultPackageRootTarget(pkg.Name)}
	if pkg.Install.Root != nil {
		rootMapping = *pkg.Install.Root
	}
	if err := p.add(sourceDir, rootMapping); err != nil {
		return nil, fmt.Errorf("installing plugin root: %w", err)
	}
	for _, rel := range pkg.Install.Executable {
		path := p.abs(filepath.Join(rootMapping.Target, filepath.FromSlash(rel)))
		for i := range p.Files {
			if p.Files[i].Path == path {
				p.Files[i].Mode |= 0o111
			}
		}
	}
	// Skills are copied as real files, never linked: FEAT-015 relies on that.
	for _, mapping := range pkg.Install.Skills {
		if err := p.add(sourceDir, mapping); err != nil {
			return nil, fmt.Errorf("installing skills: copy %q -> %q: %w", mapping.Source, mapping.Target, err)
		}
	}
	if pkg.Install.Scripts != nil {
		if err := p.AddScript(filepath.Join(sourceDir, filepath.FromSlash(rootMapping.Source)), *pkg.Install.Scripts); err != nil {
			return nil, fmt.Errorf("installing scripts: %w", err)
		}
	}
	for _, sym := range pkg.Install.Symlinks {
		p.record(sym.Target, safewrite.File{Link: ExpandHome(sym.Source)})
	}
	return p, nil
}

func (p *Prepared) abs(target string) string {
	target = ExpandHome(target)
	if filepath.IsAbs(target) {
		return filepath.Clean(target)
	}
	return filepath.Join(p.base, target)
}

// record adds one file under the name that the install record will hold.
func (p *Prepared) record(target string, f safewrite.File) {
	f.Path = p.abs(target)
	if strings.HasPrefix(target, "~") {
		p.Roots = append(p.Roots, filepath.Dir(f.Path))
	}
	p.Files = append(p.Files, f)
	p.Entry.Files = append(p.Entry.Files, ExpandHome(target))
}

// AddScript adds an executable. A target that already is a link is left alone:
// a developer points it at a checkout.
func (p *Prepared) AddScript(srcDir string, mapping InstallMapping) error {
	dst := p.abs(mapping.Target)
	if info, err := os.Lstat(dst); err == nil && info.Mode()&os.ModeSymlink != 0 {
		fmt.Fprintf(os.Stderr, "notice: %s is a symlink (developer mode, skipping copy)\n", dst)
		p.Entry.Files = append(p.Entry.Files, dst)
		return nil
	}
	first := len(p.Files)
	err := p.add(srcDir, mapping)
	for i := first; i < len(p.Files); i++ {
		p.Files[i].Mode |= 0o111
	}
	return err
}

// resourceLocation returns the download URL and the project-relative target of
// a resource such as "persona/strict-code-reviewer".
func resourceLocation(resourcePath string) (rawURL, destFile string, err error) {
	parts := strings.SplitN(resourcePath, "/", 2)
	if len(parts) != 2 {
		return "", "", fmt.Errorf("invalid resource path %q: expected <type>/<name>", resourcePath)
	}
	resourceType, resourceName := parts[0], parts[1]
	rawURL = fmt.Sprintf(
		"https://raw.githubusercontent.com/easel/ddx-library/main/%ss/%s.md",
		resourceType, resourceName,
	)
	return rawURL, ddxroot.JoinRelative("plugins", "ddx", resourceType+"s", resourceName+".md"), nil
}

// UninstallPackage removes files recorded in the entry.
func UninstallPackage(entry *InstalledEntry) error {
	var errs []string
	for _, f := range entry.Files {
		expanded := ExpandHome(f)
		if err := os.Remove(expanded); err != nil && !os.IsNotExist(err) {
			errs = append(errs, fmt.Sprintf("removing %s: %v", f, err))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("uninstall errors: %s", strings.Join(errs, "; "))
	}
	return nil
}

// githubTarballURL builds a GitHub release tarball URL from a repo URL and version tag.
// e.g. "https://github.com/owner/repo" + "1.0.0" →
//
//	"https://github.com/owner/repo/archive/refs/tags/v1.0.0.tar.gz"
func githubTarballURL(repoURL, version string) string {
	tag := version
	if !strings.HasPrefix(tag, "v") {
		tag = "v" + tag
	}
	return strings.TrimRight(repoURL, "/") + "/archive/refs/tags/" + tag + ".tar.gz"
}

// downloadAndExtract downloads a .tar.gz from url into destDir and returns
// the path of the single top-level directory extracted from the archive.
func downloadAndExtract(url, destDir string) (string, error) {
	resp, err := http.Get(url) //nolint:noctx
	if err != nil {
		return "", fmt.Errorf("fetching %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("fetching %s: HTTP %s", url, resp.Status)
	}

	gz, err := gzip.NewReader(resp.Body)
	if err != nil {
		return "", fmt.Errorf("reading gzip: %w", err)
	}
	defer func() { _ = gz.Close() }()

	tr := tar.NewReader(gz)
	var topDir string

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("reading tar: %w", err)
		}

		// Sanitize path to prevent directory traversal.
		clean := filepath.Clean(hdr.Name)
		if strings.HasPrefix(clean, "..") {
			continue
		}

		dest := filepath.Join(destDir, clean)

		// Skip PAX global headers (GitHub tarballs include these).
		if hdr.Typeflag == tar.TypeXGlobalHeader {
			continue
		}

		// Track the top-level directory name.
		parts := strings.SplitN(clean, string(filepath.Separator), 2)
		if topDir == "" && parts[0] != "" && parts[0] != "." {
			topDir = parts[0]
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(dest, 0755); err != nil {
				return "", err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
				return "", err
			}
			f, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, hdr.FileInfo().Mode())
			if err != nil {
				return "", err
			}
			if _, err := io.Copy(f, tr); err != nil {
				_ = f.Close()
				return "", err
			}
			_ = f.Close()
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
				return "", err
			}
			_ = os.Remove(dest)
			if err := os.Symlink(hdr.Linkname, dest); err != nil {
				return "", err
			}
		}
	}

	if topDir == "" {
		return destDir, nil
	}
	return filepath.Join(destDir, topDir), nil
}

// add lists the files of one mapping. A source folder is copied into the
// target; a single file goes to the target path, or into it when the target
// ends with a slash. A source that the package lacks is skipped.
func (p *Prepared) add(srcDir string, mapping InstallMapping) error {
	src := filepath.Join(srcDir, filepath.FromSlash(mapping.Source))
	info, err := os.Stat(src)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		target := mapping.Target
		if strings.HasSuffix(target, "/") {
			target += filepath.Base(src)
		}
		return p.addFile(src, target, info)
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		path, target := filepath.Join(src, e.Name()), filepath.Join(mapping.Target, e.Name())
		// HELIX skills use symlinks, so follow each entry.
		fi, err := os.Stat(path)
		if err != nil {
			path = recoverSkillDir(srcDir, src, e.Name())
			if fi, err = os.Stat(path); err != nil {
				continue // skip unrecoverable broken symlinks
			}
		}
		if fi.IsDir() {
			err = p.add(path, InstallMapping{Source: ".", Target: target})
		} else if fi.Mode().IsRegular() {
			err = p.addFile(path, target, fi)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (p *Prepared) addFile(src, target string, info os.FileInfo) error {
	data, err := os.ReadFile(src)
	if err == nil {
		p.record(target, safewrite.File{Data: data, Mode: 0o600 | info.Mode().Perm()})
	}
	return err
}

// EmbeddedFiles lists the files of an embedded folder as they belong in dest.
func EmbeddedFiles(src iofs.FS, dest string) ([]safewrite.File, error) {
	var files []safewrite.File
	err := iofs.WalkDir(src, ".", func(name string, d iofs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		data, err := iofs.ReadFile(src, name)
		files = append(files, safewrite.File{Path: filepath.Join(dest, filepath.FromSlash(name)), Data: data, Mode: 0o600})
		return err
	})
	return files, err
}

// PrepareResource downloads a single resource file such as
// "persona/strict-code-reviewer".
func PrepareResource(resourcePath, projectRoot string) (*Prepared, error) {
	rawURL, target, err := resourceLocation(resourcePath)
	if err != nil {
		return nil, err
	}
	base, err := filepath.Abs(projectRoot)
	if err != nil {
		return nil, err
	}
	data, err := download(rawURL)
	if err != nil {
		return nil, fmt.Errorf("downloading %s: %w", rawURL, err)
	}
	p := &Prepared{base: base, Entry: InstalledEntry{
		Name: resourcePath, Version: "latest", Type: PackageTypeResource,
		Source: "https://github.com/DocumentDrivenDX/ddx-library", InstalledAt: time.Now(),
	}}
	p.record(target, safewrite.File{Data: data, Mode: 0o600})
	return p, nil
}

func download(url string) ([]byte, error) {
	resp, err := http.Get(url) //nolint:noctx
	if err != nil {
		return nil, fmt.Errorf("fetching %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetching %s: HTTP %s", url, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

// ExpandHome expands a leading ~ to the user's home directory.
func ExpandHome(path string) string {
	if !strings.HasPrefix(path, "~") {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	return filepath.Join(home, path[1:])
}
