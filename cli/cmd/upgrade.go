package cmd

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/DocumentDrivenDX/ddx/internal/update"
	"github.com/fatih/color"
	"github.com/spf13/cobra"
)

const ddxReleaseDownloadBase = "https://github.com/DocumentDrivenDX/ddx/releases/download"

var (
	upgradeHTTPGet     = http.Get
	upgradeExecCommand = exec.Command
	upgradeReleaseBase = ddxReleaseDownloadBase
)

func (f *CommandFactory) runUpgrade(cmd *cobra.Command, args []string) error {
	checkOnly, _ := cmd.Flags().GetBool("check")
	force, _ := cmd.Flags().GetBool("force")

	cyan := color.New(color.FgCyan)
	green := color.New(color.FgGreen)
	yellow := color.New(color.FgYellow)

	out := cmd.OutOrStdout()

	_, _ = cyan.Fprintln(out, "🔍 Checking for DDx updates...")
	_, _ = fmt.Fprintln(out)

	// Get current version
	currentVersion := f.Version
	if currentVersion == "" || currentVersion == "dev" {
		currentVersion = "v0.0.1-dev"
	}

	// Fetch latest release from GitHub
	latestRelease, err := update.FetchLatestRelease()
	if err != nil {
		return fmt.Errorf("failed to check for updates: %w", err)
	}

	latestVersion := latestRelease.TagName

	// Display current and latest versions
	_, _ = fmt.Fprintf(out, "Current version: %s\n", currentVersion)
	_, _ = fmt.Fprintf(out, "Latest version:  %s\n", latestVersion)
	_, _ = fmt.Fprintln(out)

	// Compare versions
	needsUpgrade, err := update.NeedsUpgrade(currentVersion, latestVersion)
	if err != nil && !force {
		return fmt.Errorf("failed to compare versions: %w", err)
	}

	if !needsUpgrade && !force {
		_, _ = green.Fprintln(out, "✅ You are already running the latest version of DDx!")
		return nil
	}

	if checkOnly {
		if needsUpgrade {
			_, _ = yellow.Fprintln(out, "⬆️  A new version of DDx is available!")
			_, _ = fmt.Fprintln(out)
			_, _ = fmt.Fprintln(out, "To upgrade, run:")
			_, _ = green.Fprintln(out, "  ddx upgrade")
		}
		return nil
	}

	// Perform upgrade
	if force {
		_, _ = yellow.Fprintf(out, "⚠️  Force upgrading to %s...\n", latestVersion)
	} else {
		_, _ = cyan.Fprintf(out, "⬆️  Upgrading DDx from %s to %s...\n", currentVersion, latestVersion)
	}
	_, _ = fmt.Fprintln(out)

	// Download and execute install script pinned to the release tag
	if err := executeUpgrade(out, latestVersion); err != nil {
		return err
	}

	_, _ = fmt.Fprintln(out)
	_, _ = green.Fprintln(out, "✅ DDx has been upgraded successfully!")
	_, _ = fmt.Fprintln(out)
	_, _ = fmt.Fprintln(out, "Run 'ddx version' to verify the new version.")

	return nil
}

func releaseAssetURL(base, tag, asset string) string {
	return fmt.Sprintf("%s/%s/%s", strings.TrimRight(base, "/"), tag, asset)
}

// manualUpgradeCommand downloads the tagged release binary and checks it against
// the checksum published with it, so no unverified script runs.
func manualUpgradeCommand(tag string) string {
	archive := fmt.Sprintf("ddx-%s-%s.tar.gz", runtime.GOOS, runtime.GOARCH)
	check := "sha256sum -c"
	switch runtime.GOOS {
	case "darwin":
		check = "shasum -a 256 -c"
	case "windows":
		url := releaseAssetURL(upgradeReleaseBase, tag, fmt.Sprintf("ddx-windows-%s.zip", runtime.GOARCH))
		return fmt.Sprintf("Download %s and %s.sha256, compare Get-FileHash of the zip with the checksum, then replace ddx.exe.", url, url)
	}
	url := releaseAssetURL(upgradeReleaseBase, tag, archive)
	return fmt.Sprintf(`cd "$(mktemp -d)" &&
  curl -fsSLO %s &&
  curl -fsSLO %s.sha256 &&
  %s %s.sha256 &&
  tar -xzf %s ddx &&
  mkdir -p ~/.local/bin && install -m 755 ddx ~/.local/bin/ddx`, url, url, check, archive, archive)
}

func upgradeAssetUnavailable(tag, asset string, cause error) error {
	return fmt.Errorf("%w\n\nddx upgrade cannot verify an installer for release %s (no usable %s). To install the release binary yourself and verify its checksum:\n  %s",
		cause, tag, asset, manualUpgradeCommand(tag))
}

func downloadReleaseAsset(tag, asset string) ([]byte, error) {
	url := releaseAssetURL(upgradeReleaseBase, tag, asset)
	resp, err := upgradeHTTPGet(url)
	if err != nil {
		return nil, fmt.Errorf("failed to download %s: %w", asset, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to download %s: status %d", asset, resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", asset, err)
	}
	return data, nil
}

func verifyInstallScriptChecksum(script, checksumFile []byte) error {
	if len(checksumFile) == 0 {
		return fmt.Errorf("install script checksum file is missing")
	}
	line := strings.TrimSpace(string(bytes.TrimSpace(checksumFile)))
	if line == "" {
		return fmt.Errorf("install script checksum file is empty")
	}
	expectedHex := strings.Fields(line)[0]
	if len(expectedHex) != 64 {
		return fmt.Errorf("install script checksum file is malformed")
	}
	sum := sha256.Sum256(script)
	actualHex := hex.EncodeToString(sum[:])
	if !strings.EqualFold(actualHex, expectedHex) {
		return fmt.Errorf("install script checksum mismatch")
	}
	return nil
}

// executeUpgrade downloads the release-pinned install script, verifies its
// checksum, then runs it with --version set to the target tag.
func executeUpgrade(out io.Writer, tag string) error {
	scriptContent, err := downloadReleaseAsset(tag, "install.sh")
	if err != nil {
		return upgradeAssetUnavailable(tag, "install.sh", err)
	}
	checksumContent, err := downloadReleaseAsset(tag, "install.sh.sha256")
	if err != nil {
		return upgradeAssetUnavailable(tag, "install.sh.sha256", err)
	}
	if err := verifyInstallScriptChecksum(scriptContent, checksumContent); err != nil {
		return err
	}

	tmpFile, err := os.CreateTemp("", "ddx-install-*.sh")
	if err != nil {
		return fmt.Errorf("failed to create temp file: %w", err)
	}
	defer func() { _ = os.Remove(tmpFile.Name()) }()

	if _, err := tmpFile.Write(scriptContent); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("failed to write install script: %w", err)
	}
	if err := tmpFile.Chmod(0755); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("failed to make script executable: %w", err)
	}
	_ = tmpFile.Close()

	cmd := upgradeExecCommand("bash", tmpFile.Name(), "--version", tag)
	cmd.Stdout = out
	cmd.Stderr = out
	cmd.Stdin = os.Stdin

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("install script failed: %w", err)
	}

	return nil
}
