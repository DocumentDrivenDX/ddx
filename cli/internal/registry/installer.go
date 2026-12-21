package registry

import (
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

	base        string // relative targets resolve against this folder
	packageRoot string // absolute path to the extracted package tree
	pkg         *confinedPackage
	approved    []string // absolute folders the caller chose for skills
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
	w, err := safewrite.New(p.base, p.Roots...)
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
	confined, err := openConfinedPackage(sourceDir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = confined.Close() }()
	packageRoot := confined.root
	if _, err := restoreHelixSkillMirrors(confined.fs); err != nil {
		return nil, err
	}
	p := &Prepared{base: base, packageRoot: packageRoot, pkg: confined, Entry: InstalledEntry{
		Name: pkg.Name, Version: pkg.Version, Type: pkg.Type, Source: pkg.Source, InstalledAt: time.Now(),
	}}

	callerInstall := pkg.Install
	for _, m := range callerInstall.Skills {
		if filepath.IsAbs(m.Target) {
			p.approved = append(p.approved, m.Target)
		}
	}
	manifestPkg, manifestMissing, manifestIssues, manifestErr := confined.loadManifest(pkg)
	switch {
	case manifestErr == nil || (os.IsNotExist(manifestErr) && manifestMissing):
		if manifestPkg != nil {
			merged := *manifestPkg
			merged.Name = pkg.Name // the manifest cannot pick another plugin's folder
			merged.Install = preserveInstallTargets(callerInstall, manifestPkg.Install)
			pkg = &merged
		}
	case len(manifestIssues) > 0:
		return nil, fmt.Errorf("validating package manifest: %s", JoinValidationIssues(manifestIssues))
	default:
		return nil, fmt.Errorf("loading package manifest: %w", manifestErr)
	}
	if err := rejectHomeRoot(pkg); err != nil {
		return nil, err
	}
	if err := ValidatePackageDestinations(pkg, p.approved...); err != nil {
		return nil, err
	}
	if err := checkManifestDestinations(pkg.Name, callerInstall, pkg.Install); err != nil {
		return nil, err
	}
	if issues := ValidatePackageStructureConfined(confined, pkg); len(issues) > 0 {
		return nil, fmt.Errorf("validating package structure: %s", JoinValidationIssues(issues))
	}

	rootMapping := InstallMapping{Source: ".", Target: defaultPackageRootTarget(pkg.Name)}
	if pkg.Install.Root != nil {
		rootMapping = *pkg.Install.Root
	}
	if err := p.add(packageRoot, rootMapping); err != nil {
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
		if err := p.add(packageRoot, mapping); err != nil {
			return nil, fmt.Errorf("installing skills: copy %q -> %q: %w", mapping.Source, mapping.Target, err)
		}
	}
	if pkg.Install.Scripts != nil {
		if err := p.AddScript(filepath.Join(packageRoot, filepath.FromSlash(rootMapping.Source)), *pkg.Install.Scripts); err != nil {
			return nil, fmt.Errorf("installing scripts: %w", err)
		}
	}
	for _, sym := range pkg.Install.Symlinks {
		if err := p.record(sym.Target, safewrite.File{Link: ExpandHome(sym.Source)}); err != nil {
			return nil, err
		}
	}
	// The writer would find this only after writing part of the package.
	for _, link := range p.Files {
		if link.Link == "" {
			continue
		}
		for _, f := range p.Files {
			if f.Path != link.Path && pathContained(link.Path, f.Path) {
				return nil, fmt.Errorf("symlink %s is a parent of another installed file %s", link.Path, f.Path)
			}
		}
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
func (p *Prepared) record(target string, f safewrite.File) error {
	if err := validateInstallTarget(p.Entry.Name, target, p.approved); err != nil {
		return err
	}
	f.Path = p.abs(target)
	if strings.HasPrefix(target, "~") {
		binDir, err := verifiedLocalBinDirectory()
		if err != nil {
			return err
		}
		if filepath.Clean(filepath.Dir(f.Path)) != filepath.Clean(binDir) {
			return fmt.Errorf("home executable must be exactly ~/.local/bin/%s", p.Entry.Name)
		}
		p.Roots = append(p.Roots, binDir)
	}
	p.Files = append(p.Files, f)
	p.Entry.Files = append(p.Entry.Files, ExpandHome(target))
	return nil
}

// BindPackageRoot pins the absolute package tree used for confined reads during install.
func (p *Prepared) BindPackageRoot(root string) {
	p.packageRoot = canonicalPackageRoot(root)
	p.pkg = nil
}

// AddScript adds an executable. A target that already is a link is left alone:
// a developer points it at a checkout.
func (p *Prepared) AddScript(srcDir string, mapping InstallMapping) error {
	if p.packageRoot == "" {
		p.packageRoot = canonicalPackageRoot(srcDir)
	}
	if p.pkg == nil {
		var err error
		p.pkg, err = openConfinedPackage(p.packageRoot)
		if err != nil {
			return err
		}
		defer func() { _ = p.pkg.Close() }()
	}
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

// add lists the files of one mapping. A source folder is copied into the
// target; a single file goes to the target path, or into it when the target
// ends with a slash. A source that the package lacks is skipped.
func (p *Prepared) add(srcDir string, mapping InstallMapping) error {
	src := filepath.Clean(filepath.Join(srcDir, filepath.FromSlash(mapping.Source)))
	if err := ensurePackagePath(p.packageRoot, src); err != nil {
		return err
	}
	info, err := p.pkg.statAbs(src)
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
	entries, err := p.pkg.readDirAbs(src)
	if err != nil {
		return err
	}
	entries = supplementSkillEntries(p.packageRoot, src, entries)
	for _, e := range entries {
		path, target := filepath.Join(src, e.Name()), filepath.Join(mapping.Target, e.Name())
		fi, err := p.pkg.lstatAbs(path)
		if err != nil {
			if host, lerr := os.Lstat(path); lerr == nil && host.Mode()&os.ModeSymlink != 0 {
				link, _ := os.Readlink(path)
				resolved := resolveSymlinkTarget(filepath.Dir(path), link)
				if !pathContained(p.packageRoot, resolved) {
					if recovered := recoverSkillDir(p.packageRoot, src, e.Name()); recovered != "" {
						path = recovered
						fi, err = p.pkg.statAbs(path)
					} else {
						return fmt.Errorf("symlink %q points outside package", e.Name())
					}
				}
			}
			if err != nil {
				if recovered := recoverSkillDir(p.packageRoot, src, e.Name()); recovered != "" {
					path = recovered
					fi, err = p.pkg.statAbs(path)
				}
				if err != nil {
					continue // skip unrecoverable broken symlinks
				}
			}
		}
		if err == nil && fi.Mode()&os.ModeSymlink != 0 {
			linkTarget, _ := p.pkg.readlinkAbs(path)
			resolved := resolveSymlinkTarget(filepath.Dir(path), linkTarget)
			if !pathContained(p.packageRoot, resolved) {
				recovered := recoverSkillDir(p.packageRoot, src, e.Name())
				if recovered == "" {
					return fmt.Errorf("symlink %q points outside package", e.Name())
				}
				path = recovered
				fi, err = p.pkg.statAbs(path)
				if err != nil {
					continue
				}
			} else {
				fi, err = p.pkg.statAbs(path)
				if err != nil {
					continue
				}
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
	if err := ensurePackagePath(p.packageRoot, src); err != nil {
		return err
	}
	data, err := p.pkg.readFileAbs(src)
	if err == nil {
		if recErr := p.record(target, safewrite.File{Data: data, Mode: 0o600 | info.Mode().Perm()}); recErr != nil {
			return recErr
		}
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
	if err := p.record(target, safewrite.File{Data: data, Mode: 0o600}); err != nil {
		return nil, err
	}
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
