package cmd

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/DocumentDrivenDX/ddx/internal/config"
	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
	gitpkg "github.com/DocumentDrivenDX/ddx/internal/git"
	"github.com/DocumentDrivenDX/ddx/internal/testutils"
	"github.com/DocumentDrivenDX/ddx/internal/testutils/testprocess"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

var (
	cmdTestOriginalHome            string
	cmdTestOriginalXDGCacheHome    string
	cmdTestOriginalXDGDataHome     string
	cmdTestOriginalPath            string
	cmdTestOriginalFizeauCacheDir  string
	cmdTestOriginalClaudeTransport string
	cmdTestOriginalDdxProjectRoot  string
)

// TestMain clears all GIT_* environment variables before running tests so
// that tests invoking git commands operate on their own temp-dir repositories
// rather than any repository inherited from a hook invocation (e.g. GIT_DIR
// set by lefthook during pre-commit). Prefix scrub is important — lefthook
// sets GIT_AUTHOR_NAME, GIT_COMMITTER_EMAIL, GIT_CONFIG_PARAMETERS etc. that
// also leak into test subprocesses and corrupt the shared repo config.
func TestMain(m *testing.M) {
	if err := testprocess.PreserveGoCache(); err != nil {
		fmt.Fprintln(os.Stderr, "TestMain:", err)
		os.Exit(1)
	}

	cmdTestOriginalHome = os.Getenv("HOME")
	cmdTestOriginalXDGCacheHome = os.Getenv("XDG_CACHE_HOME")
	cmdTestOriginalXDGDataHome = os.Getenv("XDG_DATA_HOME")
	cmdTestOriginalPath = os.Getenv("PATH")
	cmdTestOriginalFizeauCacheDir = os.Getenv("FIZEAU_CACHE_DIR")
	cmdTestOriginalClaudeTransport = os.Getenv("FIZEAU_CLAUDE_TRANSPORT")
	cmdTestOriginalDdxProjectRoot = os.Getenv("DDX_PROJECT_ROOT")

	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GIT_") {
			if idx := strings.IndexByte(kv, '='); idx >= 0 {
				_ = os.Unsetenv(kv[:idx])
			}
		}
	}
	// Keep cmd tests hermetic. Background update checks can outlive a single
	// test and write into another test's temp HOME/TMPDIR, which makes temp-dir
	// cleanup flaky under the full suite.
	_ = os.Setenv("DDX_DISABLE_UPDATE_CHECK", "1")
	_ = os.Unsetenv("DDX_PROJECT_ROOT")
	cleanupTemp := isolateCmdTestTempRoot()
	code := testprocess.Run(m.Run, cleanupTemp)
	if err := ensureNoRealProviderCLIDescendants(os.Getpid()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = 1
	}
	os.Exit(code)
}

func isolateCmdTestTempRoot() func() error {
	tempRoot, err := os.MkdirTemp("", "ddx-cmd-tests-*")
	if err != nil {
		return func() error { return nil }
	}
	oldTmpDir, hadTmpDir := os.LookupEnv("TMPDIR")
	oldTmp, hadTmp := os.LookupEnv("TMP")
	oldXDGCacheHome, hadXDGCacheHome := os.LookupEnv("XDG_CACHE_HOME")
	oldXDG, hadXDG := os.LookupEnv("XDG_DATA_HOME")
	oldXDGState, hadXDGState := os.LookupEnv("XDG_STATE_HOME")
	oldHome, hadHome := os.LookupEnv("HOME")
	oldFizeauCacheDir, hadFizeauCacheDir := os.LookupEnv("FIZEAU_CACHE_DIR")
	oldClaudeTransport, hadClaudeTransport := os.LookupEnv("FIZEAU_CLAUDE_TRANSPORT")
	binDir, cacheDir, err := prepareCmdHermeticRoot(tempRoot)
	if err != nil {
		return func() error { return os.RemoveAll(tempRoot) }
	}
	homeDir := filepath.Join(tempRoot, "home")
	_ = os.MkdirAll(homeDir, 0o755)
	_ = os.Setenv("TMPDIR", tempRoot)
	_ = os.Setenv("TMP", tempRoot)
	_ = os.Setenv("XDG_CACHE_HOME", cacheDir)
	_ = os.Setenv("XDG_DATA_HOME", filepath.Join(tempRoot, ".local", "share"))
	_ = os.Setenv("XDG_STATE_HOME", filepath.Join(tempRoot, ".local", "state"))
	_ = os.Setenv("HOME", homeDir)
	_ = os.Setenv("FIZEAU_CACHE_DIR", filepath.Join(cacheDir, "fizeau"))
	_ = os.Setenv("FIZEAU_CLAUDE_TRANSPORT", "subprocess")
	_ = os.Setenv("PATH", binDir+string(os.PathListSeparator)+cmdTestOriginalPath)
	return func() error {
		if hadTmpDir {
			_ = os.Setenv("TMPDIR", oldTmpDir)
		} else {
			_ = os.Unsetenv("TMPDIR")
		}
		if hadTmp {
			_ = os.Setenv("TMP", oldTmp)
		} else {
			_ = os.Unsetenv("TMP")
		}
		if hadXDGCacheHome {
			_ = os.Setenv("XDG_CACHE_HOME", oldXDGCacheHome)
		} else {
			_ = os.Unsetenv("XDG_CACHE_HOME")
		}
		if hadXDG {
			_ = os.Setenv("XDG_DATA_HOME", oldXDG)
		} else {
			_ = os.Unsetenv("XDG_DATA_HOME")
		}
		if hadXDGState {
			_ = os.Setenv("XDG_STATE_HOME", oldXDGState)
		} else {
			_ = os.Unsetenv("XDG_STATE_HOME")
		}
		if hadHome {
			_ = os.Setenv("HOME", oldHome)
		} else {
			_ = os.Unsetenv("HOME")
		}
		if hadFizeauCacheDir {
			_ = os.Setenv("FIZEAU_CACHE_DIR", oldFizeauCacheDir)
		} else {
			_ = os.Unsetenv("FIZEAU_CACHE_DIR")
		}
		if hadClaudeTransport {
			_ = os.Setenv("FIZEAU_CLAUDE_TRANSPORT", oldClaudeTransport)
		} else {
			_ = os.Unsetenv("FIZEAU_CLAUDE_TRANSPORT")
		}
		if cmdTestOriginalDdxProjectRoot != "" {
			_ = os.Setenv("DDX_PROJECT_ROOT", cmdTestOriginalDdxProjectRoot)
		} else {
			_ = os.Unsetenv("DDX_PROJECT_ROOT")
		}
		if cmdTestOriginalPath != "" {
			_ = os.Setenv("PATH", cmdTestOriginalPath)
		} else {
			_ = os.Unsetenv("PATH")
		}
		return os.RemoveAll(tempRoot)
	}
}

func prepareCmdHermeticRoot(root string) (binDir, cacheDir string, err error) {
	binDir = filepath.Join(root, "bin")
	cacheDir = filepath.Join(root, ".cache")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return "", "", err
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return "", "", err
	}
	for _, name := range []string{"claude", "claude-code", "codex", "gemini"} {
		if err := writeFakeProviderBinary(filepath.Join(binDir, name), name); err != nil {
			return "", "", err
		}
	}
	return binDir, cacheDir, nil
}

func writeFakeProviderBinary(path, name string) error {
	script := fakeProviderScript(name)
	if runtime.GOOS == "windows" {
		path += ".cmd"
		script = fakeProviderCmdScript(name)
	}
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o755); err != nil {
			return err
		}
	}
	return nil
}

func fakeProviderScript(name string) string {
	switch name {
	case "claude", "claude-code":
		return `#!/bin/sh
emit_claude_stream() {
cat <<'EOF'
{"type":"system","subtype":"init","model":"claude-sonnet-4-6","session_id":"fake-session"}
{"type":"assistant","message":{"model":"claude-sonnet-4-6","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":1,"output_tokens":1}}}
{"type":"result","result":"ok","usage":{"input_tokens":1,"output_tokens":1},"session_id":"fake-session"}
EOF
}

emit_claude_discovery() {
cat <<'EOF'
claude-sonnet-4-6
sonnet-4.6
opus-4.7
--effort <level> (low, medium, high, xhigh, max)
EOF
}

case " $* " in
  *" --version "*|*" -V "*|*" version "*)
    printf '%s\n' 'claude-code 0.0.0'
    exit 0
    ;;
  *" --help "*|*" -h "*|*" help "*)
    printf '%s\n' 'Usage: claude [options]' '  --effort <level> (low, medium, high, xhigh, max)'
    exit 0
    ;;
  *" --output-format stream-json "*|*" --print "*)
    emit_claude_stream
    exit 0
    ;;
esac

printf '%s\n' '> '
emit_claude_discovery
exit 0
`
	case "codex":
		return `#!/bin/sh
emit_codex_stream() {
cat <<'EOF'
{"type":"output","item":{"type":"agent_message","text":"ok"}}
{"type":"turn.completed","usage":{"input_tokens":1,"output_tokens":1}}
EOF
}

emit_codex_discovery() {
cat <<'EOF'
gpt-5.4
gpt-5.4-mini
EOF
}

case " $* " in
  *" --version "*|*" -V "*|*" version "*)
    printf '%s\n' 'codex 0.0.0'
    exit 0
    ;;
  *" --help "*|*" -h "*|*" help "*)
    printf '%s\n' 'Usage: codex [options]' '  gpt-5.4' '  gpt-5.4-mini'
    exit 0
    ;;
  *" exec --json "*|*" exec --json")
    emit_codex_stream
    exit 0
    ;;
esac

printf '%s\n' '› '
emit_codex_discovery
exit 0
`
	case "gemini":
		return `#!/bin/sh
emit_gemini_stream() {
cat <<'EOF'
{"type":"message","role":"assistant","content":"ok"}
{"type":"result","status":"success","stats":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}
EOF
}

emit_gemini_quota() {
cat <<'EOF'
Pro
10% used
Resets tomorrow
Flash Lite
0% used
Resets tomorrow
Flash
5% used
Resets tomorrow
EOF
}

case " $* " in
  *" --version "*|*" -V "*|*" version "*)
    printf '%s\n' 'gemini 0.0.0'
    exit 0
    ;;
  *" --help "*|*" -h "*|*" help "*)
    printf '%s\n' 'Usage: gemini [options]' '  gemini-2.5-pro' '  gemini-2.5-flash'
    exit 0
    ;;
  *" --output-format stream-json "*)
    emit_gemini_stream
    exit 0
    ;;
esac

printf '%s\n' '> '
emit_gemini_quota
exit 0
`
	default:
		return "#!/bin/sh\nexit 0\n"
	}
}

func fakeProviderCmdScript(name string) string {
	switch name {
	case "claude", "claude-code":
		return "@echo off\r\necho claude-sonnet-4-6\r\necho sonnet-4.6\r\necho opus-4.7\r\necho --effort ^<level^> (low, medium, high, xhigh, max)\r\nexit /b 0\r\n"
	case "codex":
		return "@echo off\r\necho gpt-5.4\r\necho gpt-5.4-mini\r\nexit /b 0\r\n"
	case "gemini":
		return "@echo off\r\necho Pro\r\necho 10%% used\r\necho Resets tomorrow\r\necho Flash Lite\r\necho 0%% used\r\necho Resets tomorrow\r\necho Flash\r\necho 5%% used\r\necho Resets tomorrow\r\nexit /b 0\r\n"
	default:
		return "@echo off\r\nexit /b 0\r\n"
	}
}

func installCmdHermeticEnv(t *testing.T, root string) string {
	t.Helper()

	return installCmdHermeticEnvAt(t, root, root, root)
}

func installCmdHermeticEnvAt(t *testing.T, binRoot, homeRoot, stateRoot string) string {
	t.Helper()

	binDir, _, err := prepareCmdHermeticRoot(binRoot)
	require.NoError(t, err)

	t.Setenv("HOME", homeRoot)
	t.Setenv("TMPDIR", stateRoot)
	t.Setenv("TMP", stateRoot)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(stateRoot, ".cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(stateRoot, ".local", "share"))
	t.Setenv("FIZEAU_CACHE_DIR", filepath.Join(stateRoot, ".cache", "fizeau"))
	t.Setenv("FIZEAU_CLAUDE_TRANSPORT", "subprocess")
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return homeRoot
}

func installCmdHermeticEnvIfUnset(t *testing.T, binRoot, homeRoot, stateRoot string) string {
	t.Helper()

	binDir, _, err := prepareCmdHermeticRoot(binRoot)
	require.NoError(t, err)

	if _, ok := os.LookupEnv("HOME"); !ok {
		t.Setenv("HOME", homeRoot)
	}
	if _, ok := os.LookupEnv("TMPDIR"); !ok {
		t.Setenv("TMPDIR", stateRoot)
	}
	if _, ok := os.LookupEnv("TMP"); !ok {
		t.Setenv("TMP", stateRoot)
	}
	if _, ok := os.LookupEnv("XDG_CACHE_HOME"); !ok {
		t.Setenv("XDG_CACHE_HOME", filepath.Join(stateRoot, ".cache"))
	}
	if _, ok := os.LookupEnv("XDG_DATA_HOME"); !ok {
		t.Setenv("XDG_DATA_HOME", filepath.Join(stateRoot, ".local", "share"))
	}
	if _, ok := os.LookupEnv("FIZEAU_CACHE_DIR"); !ok {
		t.Setenv("FIZEAU_CACHE_DIR", filepath.Join(stateRoot, ".cache", "fizeau"))
	}
	if _, ok := os.LookupEnv("FIZEAU_CLAUDE_TRANSPORT"); !ok {
		t.Setenv("FIZEAU_CLAUDE_TRANSPORT", "subprocess")
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return homeRoot
}

// buildTestLibraryFixture creates a per-test bare git repository that mimics
// the upstream ddx library. The repo lives under t.TempDir() and is cleaned up
// automatically with the test.
func buildTestLibraryFixture(t *testing.T) string {
	t.Helper()

	_, filename, _, _ := runtime.Caller(0)
	cmdDir := filepath.Dir(filename)
	fixtureDir := filepath.Join(cmdDir, "..", "test", "fixtures", "ddx-library")
	fixtureDir, err := filepath.Abs(fixtureDir)
	require.NoError(t, err)

	root := t.TempDir()
	workingRepo := filepath.Join(root, ".test-library")
	bareRepo := filepath.Join(root, ".test-library.git")

	require.NoError(t, os.MkdirAll(workingRepo, 0o755))
	require.NoError(t, syncDirectory(fixtureDir, workingRepo))

	cmds := []struct {
		args []string
		dir  string
	}{
		{[]string{"git", "init", "-b", "master"}, workingRepo},
		{[]string{"git", "config", "user.email", "test@example.com"}, workingRepo},
		{[]string{"git", "config", "user.name", "Test User"}, workingRepo},
		{[]string{"git", "add", "."}, workingRepo},
		{[]string{"git", "commit", "--allow-empty", "-m", "Test fixture"}, workingRepo},
		{[]string{"git", "init", "--bare", bareRepo}, ""},
		{[]string{"git", "remote", "add", "origin", bareRepo}, workingRepo},
		{[]string{"git", "push", "origin", "master"}, workingRepo},
	}

	for _, c := range cmds {
		cmd := exec.Command(c.args[0], c.args[1:]...)
		if c.dir != "" {
			cmd.Dir = c.dir
		}
		cmd.Env = gitpkg.CleanEnv()
		output, err := cmd.CombinedOutput()
		require.NoErrorf(t, err, "failed to run %v\nOutput: %s", c.args, output)
	}

	return bareRepo
}

// syncDirectory copies files from src to dst, preserving directory structure
func syncDirectory(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// Skip .git directories from source
		if info.IsDir() && info.Name() == ".git" {
			return filepath.SkipDir
		}

		// Calculate relative path
		relPath, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}

		dstPath := filepath.Join(dst, relPath)

		if info.IsDir() {
			return os.MkdirAll(dstPath, info.Mode())
		}

		// Copy file
		srcFile, err := os.Open(path)
		if err != nil {
			return err
		}
		defer func() { _ = srcFile.Close() }()

		dstFile, err := os.Create(dstPath)
		if err != nil {
			return err
		}
		defer func() { _ = dstFile.Close() }()

		if _, err := dstFile.ReadFrom(srcFile); err != nil {
			return err
		}

		return os.Chmod(dstPath, info.Mode())
	})
}

// TestEnvironment provides isolated testing environment for .ddx/config.yaml
type TestEnvironment struct {
	Dir            string
	ConfigPath     string
	LibraryPath    string
	TestLibraryURL string
	GitInitialized bool

	// Optional customizations
	Platform     string
	Architecture string
	HomeDir      string

	t *testing.T
}

// TestEnvOption is a functional option for configuring TestEnvironment
type TestEnvOption func(*TestEnvironment)

// WithGitInit controls whether to initialize a git repository
func WithGitInit(init bool) TestEnvOption {
	return func(te *TestEnvironment) {
		te.GitInitialized = init
	}
}

// WithPlatform sets the platform and architecture for installation tests
func WithPlatform(platform, arch string) TestEnvOption {
	return func(te *TestEnvironment) {
		te.Platform = platform
		te.Architecture = arch
	}
}

// WithHomeDir sets a custom home directory
func WithHomeDir(homeDir string) TestEnvOption {
	return func(te *TestEnvironment) {
		te.HomeDir = homeDir
	}
}

// WithCustomLibraryURL sets a custom library repository URL
func WithCustomLibraryURL(url string) TestEnvOption {
	return func(te *TestEnvironment) {
		te.TestLibraryURL = url
	}
}

// NewTestEnvironment creates a clean test environment with temp directory
// By default: creates git repo, uses test-library fixture via file:// URL
func NewTestEnvironment(t *testing.T, opts ...TestEnvOption) *TestEnvironment {
	t.Helper()

	// Command fixtures should be hermetic. The update checker runs in a
	// background goroutine and can outlive a test's temp HOME/config dirs.
	t.Setenv("DDX_DISABLE_UPDATE_CHECK", "1")

	tempDir := t.TempDir()
	hermeticRoot := t.TempDir()
	installCmdHermeticEnvIfUnset(t, hermeticRoot, hermeticRoot, hermeticRoot)
	ddxDir := filepath.Join(tempDir, ddxroot.DirName)
	configPath := filepath.Join(ddxDir, "config.yaml")

	te := &TestEnvironment{
		Dir:            tempDir,
		ConfigPath:     configPath,
		LibraryPath:    filepath.Join(ddxDir, "library"),
		GitInitialized: true, // default: init git
		t:              t,
	}

	// Apply options
	for _, opt := range opts {
		opt(te)
	}

	// Set default test library URL if not customized
	if te.TestLibraryURL == "" {
		te.TestLibraryURL = "file://" + buildTestLibraryFixture(t)
	}

	// Create .ddx directory
	require.NoError(t, os.MkdirAll(ddxDir, 0755))

	// Initialize git repository if requested
	if te.GitInitialized {
		te.initGit()
	}

	return te
}

// initGit initializes a git repository in the test directory
func (te *TestEnvironment) initGit() {
	te.t.Helper()

	// Strip inherited git env vars so git commands operate on the test
	// directory's own repository, not any repository inherited from a
	// hook or parent process (e.g. GIT_DIR set by lefthook).
	cleanEnv := gitpkg.CleanEnv()

	// git init
	gitInit := exec.Command("git", "init")
	gitInit.Dir = te.Dir
	gitInit.Env = cleanEnv
	require.NoError(te.t, gitInit.Run(), "git init should succeed")

	// git config user.email
	gitEmail := exec.Command("git", "config", "user.email", "test@example.com")
	gitEmail.Dir = te.Dir
	gitEmail.Env = cleanEnv
	require.NoError(te.t, gitEmail.Run(), "git config user.email should succeed")

	// git config user.name
	gitName := exec.Command("git", "config", "user.name", "Test User")
	gitName.Dir = te.Dir
	gitName.Env = cleanEnv
	require.NoError(te.t, gitName.Run(), "git config user.name should succeed")

	// DDx lock sidecars are runtime coordination state, never source dirt.
	// Keep them out of fixture status assertions without creating an untracked
	// .gitignore file that would itself make the fixture dirty.
	//
	// git init's own template-copy step is what normally creates .git/info/,
	// but under some invoking environments (e.g. a restricted PATH, or a
	// template dir this environment doesn't provide) it doesn't, so
	// MkdirAll here rather than assuming the directory already exists.
	excludeDir := filepath.Join(te.Dir, ".git", "info")
	require.NoError(te.t, os.MkdirAll(excludeDir, 0o755))
	excludePath := filepath.Join(excludeDir, "exclude")
	require.NoError(te.t, os.WriteFile(excludePath, []byte(".ddx/*.lock\n"), 0o644))
}

// CreateConfig creates a config file with the given content
func (te *TestEnvironment) CreateConfig(content string) {
	te.t.Helper()
	require.NoError(te.t, os.WriteFile(te.ConfigPath, []byte(content), 0644))
}

// CreateDefaultConfig creates a minimal valid config file using test library
func (te *TestEnvironment) CreateDefaultConfig() {
	te.t.Helper()
	content := fmt.Sprintf(`version: "1.0"
library:
  path: .ddx/plugins/ddx
  repository:
    url: %s
    branch: master
persona_bindings: {}
`, te.TestLibraryURL)
	te.CreateConfig(content)
}

// CreateConfigWithCustomURL creates a config with a custom repository URL
func (te *TestEnvironment) CreateConfigWithCustomURL(url string) {
	te.t.Helper()
	content := fmt.Sprintf(`version: "1.0"
library:
  path: .ddx/plugins/ddx
  repository:
    url: %s
    branch: master
persona_bindings: {}
`, url)
	te.CreateConfig(content)
}

// RunCommand runs a DDx command in the test environment and returns output
func (te *TestEnvironment) RunCommand(args ...string) (string, error) {
	te.t.Helper()
	factory := NewCommandFactory(te.Dir)
	cmd := factory.NewRootCommand()
	cmd.SetArgs(args)

	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)

	err := cmd.Execute()
	return buf.String(), err
}

// InitWithDDx properly initializes DDx in the test environment using ddx init
// If git is initialized, creates an initial commit before running ddx init.
// Otherwise uses --no-git flag. In CI environments, always uses --no-git.
func (te *TestEnvironment) InitWithDDx(flags ...string) {
	te.t.Helper()

	// Check if we should skip git operations
	hasNoGitFlag := false
	for _, flag := range flags {
		if flag == "--no-git" {
			hasNoGitFlag = true
			break
		}
	}

	// If git is initialized and we're not using --no-git, create initial commit
	if te.GitInitialized && !hasNoGitFlag {
		cleanEnv := gitpkg.CleanEnv()
		te.CreateFile("README.md", "# Test Project")
		gitAdd := exec.Command("git", "add", ".")
		gitAdd.Dir = te.Dir
		gitAdd.Env = cleanEnv
		require.NoError(te.t, gitAdd.Run())
		gitCommit := exec.Command("git", "commit", "-m", "Initial commit")
		gitCommit.Dir = te.Dir
		gitCommit.Env = cleanEnv
		require.NoError(te.t, gitCommit.Run())
	}

	// Default flags if none provided
	if len(flags) == 0 {
		if te.GitInitialized {
			// Use --repository and --branch flags to specify test library
			flags = []string{"--repository", te.TestLibraryURL, "--branch", "master", "--silent", "--skip-claude-injection"}
		} else {
			// No git, use --no-git flag
			flags = []string{"--no-git", "--silent", "--skip-claude-injection"}
		}
	}

	args := append([]string{"init"}, flags...)
	output, err := te.RunCommand(args...)
	require.NoError(te.t, err, "init should succeed: %s", output)
}

// LoadConfig loads the config using ConfigLoader
func (te *TestEnvironment) LoadConfig() (*config.Config, error) {
	loader, err := config.NewConfigLoaderWithWorkingDir(te.Dir)
	if err != nil {
		return nil, err
	}
	return loader.LoadConfig()
}

// CreateFile creates any file in the test environment
func (te *TestEnvironment) CreateFile(relativePath, content string) {
	te.t.Helper()
	fullPath := filepath.Join(te.Dir, relativePath)
	dir := filepath.Dir(fullPath)
	require.NoError(te.t, os.MkdirAll(dir, 0755))
	require.NoError(te.t, os.WriteFile(fullPath, []byte(content), 0644))
}

func TestNoSharedTmpFixtureLeaks(t *testing.T) {
	for _, path := range []string{"/tmp/.test-library", "/tmp/.test-library.git"} {
		_, err := os.Stat(path)
		if err == nil {
			t.Fatalf("unexpected shared fixture path exists: %s", path)
		}
		if !os.IsNotExist(err) {
			t.Fatalf("expected %s to be absent, got: %v", path, err)
		}
	}
}

func TestProviderDiscoveryGuard_RedirectsCacheToTempRoot(t *testing.T) {
	root := t.TempDir()
	installCmdHermeticEnv(t, root)

	cacheDir := os.Getenv("FIZEAU_CACHE_DIR")
	require.NotEmpty(t, cacheDir)
	require.Equal(t, filepath.Join(root, ".cache", "fizeau"), cacheDir)
	require.True(t, strings.HasPrefix(cacheDir, root), "FIZEAU_CACHE_DIR=%q must live under %q", cacheDir, root)
	require.True(t, strings.HasPrefix(os.Getenv("HOME"), root), "HOME must live under temp root")
	require.True(t, strings.HasPrefix(os.Getenv("XDG_CACHE_HOME"), root), "XDG_CACHE_HOME must live under temp root")
	require.Equal(t, "subprocess", os.Getenv("FIZEAU_CLAUDE_TRANSPORT"))
	require.NotEqual(t, filepath.Join(cmdTestOriginalHome, ".cache", "fizeau"), cacheDir, "must not fall back to the operator's real cache")
}

func TestProviderDiscoveryGuard_FakeProviderCLIsOnPath(t *testing.T) {
	root := t.TempDir()
	installCmdHermeticEnv(t, root)

	wantBinDir := filepath.Join(root, "bin")
	for _, name := range []string{"claude", "claude-code", "codex", "gemini"} {
		path, err := exec.LookPath(name)
		require.NoErrorf(t, err, "%s must resolve on the hermetic PATH", name)
		require.Truef(t, strings.HasPrefix(path, wantBinDir+string(os.PathSeparator)),
			"%s must resolve from fake bin dir %q; got %q", name, wantBinDir, path)
	}
}

// NewTestRootCommand creates a fresh root command for tests using isolated temp directory
// This is the preferred way to create test commands - it ensures test isolation.
func NewTestRootCommand(t *testing.T) *CommandFactory {
	t.Helper()
	tempDir := t.TempDir()
	return NewCommandFactory(tempDir)
}

// NewTestRootCommandWithDir creates a test command with a specific working directory
// Use this when your test needs to operate in a specific directory.
func NewTestRootCommandWithDir(dir string) *CommandFactory {
	return NewCommandFactory(dir)
}

// executeCommand is a helper to execute commands with captured output (legacy compatibility)
// New tests should use TestEnvironment.RunCommand() instead
func executeCommand(root *cobra.Command, args ...string) (output string, err error) {
	buf := new(bytes.Buffer)
	root.SetOut(buf)
	root.SetErr(buf)
	root.SetArgs(args)

	err = root.Execute()
	return buf.String(), err
}

func TestIsolatedTestHomeKeepsGoCache(t *testing.T) {
	testutils.AssertIsolatedGoCache(t)
}
