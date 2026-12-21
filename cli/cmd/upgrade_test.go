package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVerifyInstallScriptChecksum_acceptsMatch(t *testing.T) {
	script := []byte("#!/bin/bash\necho ok\n")
	sum := sha256.Sum256(script)
	line := hex.EncodeToString(sum[:]) + "  install.sh\n"
	require.NoError(t, verifyInstallScriptChecksum(script, []byte(line)))
}

func TestVerifyInstallScriptChecksum_rejectsMismatch(t *testing.T) {
	script := []byte("#!/bin/bash\necho ok\n")
	line := strings.Repeat("0", 64) + "  install.sh\n"
	err := verifyInstallScriptChecksum(script, []byte(line))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "checksum")
}

func TestVerifyInstallScriptChecksum_rejectsMissingChecksum(t *testing.T) {
	err := verifyInstallScriptChecksum([]byte("x"), nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "checksum")
}

func TestExecuteUpgrade_runsNothingWhenChecksumMissing(t *testing.T) {
	script := []byte("#!/bin/bash\necho pwned\n")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/install.sh"):
			_, _ = w.Write(script)
		case strings.HasSuffix(r.URL.Path, "/install.sh.sha256"):
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oldBase := upgradeReleaseBase
	oldGet := upgradeHTTPGet
	oldExec := upgradeExecCommand
	t.Cleanup(func() {
		upgradeReleaseBase = oldBase
		upgradeHTTPGet = oldGet
		upgradeExecCommand = oldExec
	})
	upgradeReleaseBase = srv.URL
	upgradeHTTPGet = http.Get
	var ran bool
	upgradeExecCommand = func(name string, arg ...string) *exec.Cmd {
		ran = true
		return exec.Command("false")
	}

	err := executeUpgrade(io.Discard, "v9.9.9")
	require.Error(t, err)
	assert.False(t, ran, "bash must not run without a verified checksum")
}

func TestExecuteUpgrade_runsNothingWhenChecksumMismatch(t *testing.T) {
	script := []byte("#!/bin/bash\necho pwned\n")
	badLine := strings.Repeat("a", 64) + "  install.sh\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/install.sh"):
			_, _ = w.Write(script)
		case strings.HasSuffix(r.URL.Path, "/install.sh.sha256"):
			_, _ = io.WriteString(w, badLine)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oldBase := upgradeReleaseBase
	oldGet := upgradeHTTPGet
	oldExec := upgradeExecCommand
	t.Cleanup(func() {
		upgradeReleaseBase = oldBase
		upgradeHTTPGet = oldGet
		upgradeExecCommand = oldExec
	})
	upgradeReleaseBase = srv.URL
	upgradeHTTPGet = http.Get
	var ran bool
	upgradeExecCommand = func(name string, arg ...string) *exec.Cmd {
		ran = true
		return exec.Command("false")
	}

	err := executeUpgrade(io.Discard, "v9.9.9")
	require.Error(t, err)
	assert.False(t, ran)
}

func TestExecuteUpgrade_passesVersionWhenChecksumMatches(t *testing.T) {
	script := []byte("#!/bin/bash\necho ok\n")
	sum := sha256.Sum256(script)
	line := hex.EncodeToString(sum[:]) + "  install.sh\n"
	tag := "v1.2.3"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/install.sh"):
			_, _ = w.Write(script)
		case strings.HasSuffix(r.URL.Path, "/install.sh.sha256"):
			_, _ = io.WriteString(w, line)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oldBase := upgradeReleaseBase
	oldGet := upgradeHTTPGet
	oldExec := upgradeExecCommand
	t.Cleanup(func() {
		upgradeReleaseBase = oldBase
		upgradeHTTPGet = oldGet
		upgradeExecCommand = oldExec
	})
	upgradeReleaseBase = srv.URL
	upgradeHTTPGet = http.Get

	var gotArgs []string
	upgradeExecCommand = func(name string, arg ...string) *exec.Cmd {
		gotArgs = append([]string{name}, arg...)
		return exec.Command("true")
	}

	require.NoError(t, executeUpgrade(io.Discard, tag))
	require.GreaterOrEqual(t, len(gotArgs), 4)
	assert.Equal(t, "bash", gotArgs[0])
	assert.Contains(t, gotArgs, "--version")
	idx := indexOf(gotArgs, "--version")
	require.NotEqual(t, -1, idx)
	assert.Equal(t, tag, gotArgs[idx+1])
}

func indexOf(slice []string, val string) int {
	for i, s := range slice {
		if s == val {
			return i
		}
	}
	return -1
}

func TestReleaseAssetURL(t *testing.T) {
	got := releaseAssetURL("https://example.com/dl", "v1.0.0", "install.sh")
	assert.Equal(t, fmt.Sprintf("%s/v1.0.0/install.sh", "https://example.com/dl"), got)
}
