package git

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// A checkout's own config can name programs for git to run. harden overrides
// those settings for one invocation. Settings from the user's global and system
// config keep working.
//
// Known differences from plain git:
//   - A filter defined only in the checkout's config (git-crypt, nbstripout,
//     "git lfs install --local") is not applied, so files it covers may show
//     as modified.
//   - A checkout that configures git-lfs extension commands gets no filters
//     or diff helpers.
//   - git does not look inside submodules (see SubmodulesDirty), and
//     submodule "ignore" settings do not apply.
//   - Partial clones do not fetch missing objects (see Explain).
//
// Limit: git has no option to ignore a repository's config, and filter, diff
// and hook names are arbitrary, so only the names present when Command reads
// the config are overridden. Settings with fixed names are always overridden.
// Do not use this on a checkout that another process is writing.

type configEntry struct{ key, value string }

// minVersion is the oldest git that honours the overrides: config from the
// environment arrived in 2.31, and before 2.36 "core.fsmonitor=false" names a
// program.
var minVersion = [2]int{2, 36}

// ErrUnsupportedGit reports a git too old to read a checkout safely.
var ErrUnsupportedGit = errors.New("git 2.36 or newer is required")

var versions sync.Map // git path -> error

func checkVersion(ctx context.Context, path string, env []string) error {
	if v, ok := versions.Load(path); ok {
		err, _ := v.(error)
		return err
	}
	c := exec.CommandContext(ctx, path, "version")
	c.Env = env
	out, err := c.Output()
	if err != nil {
		return fmt.Errorf("git version: %w", err)
	}
	var major, minor int
	if _, err := fmt.Sscanf(string(out), "git version %d.%d", &major, &minor); err != nil ||
		major < minVersion[0] || (major == minVersion[0] && minor < minVersion[1]) {
		err = fmt.Errorf("%w, found %q", ErrUnsupportedGit, strings.TrimSpace(string(out)))
		versions.Store(path, err)
		return err
	}
	versions.Store(path, nil)
	return nil
}

// subcommand returns the index of the git subcommand in args, or -1.
func subcommand(args []string) int {
	for i := 1; i < len(args); i++ {
		switch {
		case args[i] == "-c" || args[i] == "-C":
			i++
		case !strings.HasPrefix(args[i], "-"):
			return i
		}
	}
	return -1
}

func harden(ctx context.Context, cmd *exec.Cmd) {
	env := append(CleanEnv(),
		// No on-demand fetch in partial clones, and no transport at all.
		"GIT_NO_LAZY_FETCH=1",
		"GIT_ALLOW_PROTOCOL=",
	)
	base := []configEntry{
		{"core.fsmonitor", "false"},
		{"core.hooksPath", os.DevNull},
		{"log.showSignature", "false"},
		// Either of these would start another git inside a submodule.
		{"diff.submodule", "short"},
		{"status.submoduleSummary", "false"},
	}
	cmd.Env = withConfig(env, base)

	i := subcommand(cmd.Args)
	name := ""
	if i > 0 {
		name = cmd.Args[i]
	}
	// These only resolve names and read config, which runs none of the
	// programs overridden below. They need no look at the checkout's config,
	// and keep working with an old git.
	if name == "rev-parse" || name == "remote" || name == "config" {
		return
	}
	if err := checkVersion(ctx, cmd.Path, env); err != nil {
		cmd.Err = err
		return
	}

	read := exec.CommandContext(ctx, "git", "config", "--show-scope", "-z", "--get-regexp",
		`^(filter|diff|hook)\.|^lfs\.extension\.`)
	read.Dir, read.Env = cmd.Dir, cmd.Env
	out, err := read.Output()
	var exit *exec.ExitError
	// Exit status 1 means no key matched. Anything else leaves the checkout's
	// config unknown, so the command must not run.
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		if exit != nil {
			err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exit.Stderr)))
		}
		cmd.Err = fmt.Errorf("reading git config: %w", err)
		return
	}
	overrides, unsafeDiff := overridesFor(string(out))
	cmd.Env = withConfig(env, append(base, overrides...))

	var flags []string
	if name == "status" || name == "diff" {
		flags = append(flags, "--ignore-submodules=dirty")
	}
	if unsafeDiff && (name == "diff" || name == "log" || name == "show") {
		// These cannot be unset by config, only switched off by flag.
		flags = append(flags, "--no-ext-diff", "--no-textconv")
	}
	if len(flags) > 0 {
		cmd.Args = slices.Insert(cmd.Args, i+1, flags...)
	}
}

// overridesFor takes "git config --show-scope -z" output and returns the
// entries that neutralize the checkout's settings, and whether diff helpers
// must be switched off.
func overridesFor(listing string) (entries []configEntry, unsafeDiff bool) {
	global, local := map[string]string{}, map[string]bool{}
	// Output is NUL-separated pairs: scope, then "key\nvalue".
	fields := strings.Split(listing, "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		key, value, found := strings.Cut(fields[i+1], "\n")
		if !found {
			value = "true" // a key with no "=" is a true boolean
		}
		switch fields[i] {
		case "local", "worktree":
			local[key] = true
		case "system", "global":
			global[key] = value
		}
	}

	set := map[string]string{}
	lfsCommands := false
	for key := range local {
		// Subsection names may contain dots; the variable name is last.
		dot := strings.LastIndexByte(key, '.')
		section, name := key[:strings.IndexByte(key, '.')], key[dot+1:]
		switch {
		case section == "filter" && (name == "clean" || name == "smudge" || name == "process"):
			set[key] = global[key]
		case section == "filter" && name == "required":
			if value, ok := global[key]; ok {
				set[key] = value
			} else {
				set[key] = "false"
			}
		case section == "diff" && (name == "external" || name == "command" || name == "textconv"):
			unsafeDiff = true
		case section == "hook" && dot > len(section):
			set[key[:dot]+".enabled"] = "false"
		case section == "lfs" && (name == "clean" || name == "smudge"):
			lfsCommands = true
		}
	}
	if lfsCommands {
		// git-lfs reads the checkout's config itself and runs these, and any
		// filter or diff helper may lead to git-lfs, whatever its name.
		unsafeDiff = true
		// Applied last.
		for _, key := range slices.Concat(slices.Collect(maps.Keys(global)), slices.Collect(maps.Keys(local))) {
			if !strings.HasPrefix(key, "filter.") {
				continue
			}
			driver := key[:strings.LastIndexByte(key, '.')]
			set[driver+".clean"], set[driver+".smudge"], set[driver+".process"] = "", "", ""
			set[driver+".required"] = "false"
		}
	}
	for _, key := range slices.Sorted(maps.Keys(set)) {
		entries = append(entries, configEntry{key, set[key]})
	}
	return entries, unsafeDiff
}

// withConfig returns env plus config that outranks every config file.
func withConfig(env []string, entries []configEntry) []string {
	out := slices.Clone(env)
	out = append(out, "GIT_CONFIG_COUNT="+strconv.Itoa(len(entries)))
	for i, e := range entries {
		n := strconv.Itoa(i)
		out = append(out, "GIT_CONFIG_KEY_"+n+"="+e.key, "GIT_CONFIG_VALUE_"+n+"="+e.value)
	}
	return out
}

// Explain says what to do about a failure caused by an object that is not
// available locally. Other errors are returned unchanged. err must come from
// Output, which captures stderr.
func Explain(err error) error {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return err
	}
	stderr := string(exit.Stderr)
	// A missing blob names the promisor remote; a missing tree does not.
	for _, sign := range []string{"from promisor remote", "unable to read tree"} {
		if strings.Contains(stderr, sign) {
			return fmt.Errorf("%w: %s\nAn object is not available locally and ddx does not download it. "+
				"Do not fetch it with git inside a checkout you do not trust; "+
				"make a full clone from a remote you trust and run ddx there", err, strings.TrimSpace(stderr))
		}
	}
	return err
}
