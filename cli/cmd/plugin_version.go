package cmd

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/DocumentDrivenDX/ddx/internal/registry"
	updatepkg "github.com/DocumentDrivenDX/ddx/internal/update"
)

var releaseVersionPattern = regexp.MustCompile(`^v?\d+\.\d+\.\d+(-alpha\d+)?$`)

// resolvePluginVersion returns the version of pkg that install and update
// should download.
//
// The default ddx plugin ships from this repository, so a released binary
// installs it from its own release tag: that tag provably exists because the
// binary was built from it. Every other case — a dev build, or another
// plugin such as helix — comes from a latest-release lookup on GitHub. Other
// plugins may fall back to their builtin registry pin when that lookup fails.
func (f *CommandFactory) resolvePluginVersion(pkg *registry.Package) (string, error) {
	if pkg.Name == "ddx" && !isDevBuild(f.Version) {
		return strings.TrimPrefix(f.Version, "v"), nil
	}
	release, err := f.updateFetchLatestReleaseForRepo(pkg.Source)
	if err != nil {
		if pkg.Version != "" {
			return pkg.Version, nil
		}
		return "", fmt.Errorf("resolving the latest %s release: %w", pkg.Name, err)
	}
	if release == nil {
		return "", fmt.Errorf("resolving the latest %s release: GitHub returned no release", pkg.Name)
	}
	version := strings.TrimPrefix(release.TagName, "v")
	if strings.TrimSpace(version) == "" {
		return "", fmt.Errorf("resolving the latest %s release: GitHub returned an empty tag name", pkg.Name)
	}
	return version, nil
}

// isDevBuild reports whether the binary was built without a release version.
// It mirrors the checks in checkVersionStaleness and friends.
func isDevBuild(version string) bool {
	return !releaseVersionPattern.MatchString(version)
}

func versionIsNewer(candidate, current string) bool {
	newer, err := updatepkg.NeedsUpgrade(current, candidate)
	return err == nil && newer
}
