package cmd

import (
	"testing"
	"time"

	"github.com/DocumentDrivenDX/ddx/internal/agent"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWorkAttemptWallClock_LoopRuntimeHonorsFlag proves that "ddx work
// --attempt-wall-clock <duration>" reaches agent.ExecuteBeadLoopRuntime (the
// struct handed to worker.Run, which owns the live attempt timer) and not
// only executeloop.ExecuteLoopSpec. Prior to ddx-47e54cc9 the flag stopped at
// the spec: the worker.Run call site never copied AttemptWallClock /
// AttemptWallClockSet, so effectiveAttemptWallClock silently fell back to the
// 30-minute DefaultAttemptWallClock regardless of the flag.
func TestWorkAttemptWallClock_LoopRuntimeHonorsFlag(t *testing.T) {
	env := NewTestEnvironment(t)
	env.CreateDefaultConfig()
	factory := NewCommandFactory(env.Dir)

	cases := []struct {
		name         string
		value        string
		wantDuration time.Duration
		wantSet      bool
	}{
		{name: "explicit_duration", value: "45m", wantDuration: 45 * time.Minute, wantSet: true},
		{name: "explicit_zero_disable", value: "0s", wantDuration: 0, wantSet: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := factory.NewRootCommand()
			cmd, _, err := root.Find([]string{"work"})
			require.NoError(t, err)
			require.NoError(t, cmd.Flags().Set("project", env.Dir))
			require.NoError(t, cmd.Flags().Set("allow-non-default-branch", "true"))
			require.NoError(t, cmd.Flags().Set("attempt-wall-clock", tc.value))

			spec, _, _, err := factory.resolveExecuteLoopSpec(cmd, true)
			require.NoError(t, err)

			var loopRuntime agent.ExecuteBeadLoopRuntime
			applyAttemptWallClockToLoopRuntime(&loopRuntime, spec.AttemptWallClock.Duration, spec.AttemptWallClockSet)

			assert.Equal(t, tc.wantDuration, loopRuntime.AttemptWallClock)
			assert.Equal(t, tc.wantSet, loopRuntime.AttemptWallClockSet)
		})
	}
}

// TestTryAttemptWallClock_LoopRuntimeHonorsFlag is the "ddx try" equivalent of
// TestWorkAttemptWallClock_LoopRuntimeHonorsFlag: it proves --attempt-wall-clock
// reaches agent.ExecuteBeadLoopRuntime via the same shared
// applyAttemptWallClockToLoopRuntime helper "ddx try" uses at its worker.Run
// call site, driven from the raw flag reads "ddx try" performs (it does not
// build an executeloop.ExecuteLoopSpec).
func TestTryAttemptWallClock_LoopRuntimeHonorsFlag(t *testing.T) {
	env := NewTestEnvironment(t)
	env.CreateDefaultConfig()
	factory := NewCommandFactory(env.Dir)

	cases := []struct {
		name         string
		value        string
		wantDuration time.Duration
		wantSet      bool
	}{
		{name: "explicit_duration", value: "45m", wantDuration: 45 * time.Minute, wantSet: true},
		{name: "explicit_zero_disable", value: "0s", wantDuration: 0, wantSet: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := factory.NewRootCommand()
			cmd, _, err := root.Find([]string{"try"})
			require.NoError(t, err)
			require.NoError(t, cmd.Flags().Set("project", env.Dir))
			require.NoError(t, cmd.Flags().Set("attempt-wall-clock", tc.value))

			attemptWallClock, err := cmd.Flags().GetDuration("attempt-wall-clock")
			require.NoError(t, err)

			var loopRuntime agent.ExecuteBeadLoopRuntime
			applyAttemptWallClockToLoopRuntime(&loopRuntime, attemptWallClock, cmd.Flags().Changed("attempt-wall-clock"))

			assert.Equal(t, tc.wantDuration, loopRuntime.AttemptWallClock)
			assert.Equal(t, tc.wantSet, loopRuntime.AttemptWallClockSet)
		})
	}
}
