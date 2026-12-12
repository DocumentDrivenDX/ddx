package config

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

const library = "library:\n  path: p\n  repository:\n    url: https://example.com/l\n    branch: main\n"

// retireSettings removes every retirable key from the schema for one test.
func retireSettings(t *testing.T) {
	t.Helper()
	schema := SchemaForTest()
	saved := *schema
	t.Cleanup(func() { *schema = saved })
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(saved, &parsed))
	properties := parsed["properties"].(map[string]any)
	for _, key := range retirableKeys {
		if key == "server" {
			require.NotContains(t, properties, key, "the retired server setting must stay out of the schema")
		} else {
			require.Contains(t, properties, key, "every other retirable key must still be in the schema")
		}
		delete(properties, key)
	}
	var err error
	*schema, err = json.Marshal(parsed)
	require.NoError(t, err)
}

func TestRetiredSettings_ServerCompatibility(t *testing.T) {
	text := []byte("version: \"1.0\"\n" + library + "server:\n  tsnet:\n    enabled: true\n")
	_, err := ParseSettings("config.yaml", text)
	require.NoError(t, err)
	reset, err := ResetSettings(text)
	require.NoError(t, err)
	assert.Equal(t, decode(t, text)["server"], decode(t, reset)["server"])
}

func decode(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var v map[string]any
	require.NoError(t, yaml.Unmarshal(data, &v), string(data))
	return v
}

func TestRetiredSettings_AreSkippedWhenReading(t *testing.T) {
	// A removed provider field and a value of the wrong type.
	text := []byte("version: \"1.0\"\n" + library + "agent:\n  model: x\nexecutions: [odd]\n")
	_, err := ParseSettings("config.yaml", text)
	require.Error(t, err, "while the key is in the schema it is checked as before")

	retireSettings(t)
	cfg, err := ParseSettings("config.yaml", text)
	require.NoError(t, err)
	assert.Equal(t, "p", cfg.Library.Path)

	_, err = ParseSettings("config.yaml", append(text, "never_valid: 1\n"...))
	require.Error(t, err, "a key that was never valid must still fail")
}

func TestEditSettings_LeavesTheRestAlone(t *testing.T) {
	text := []byte("# mine\nversion: \"1.0\"\n" + library + "agent: # keep\n  odd: {nested: 1}\n")
	got, err := EditSettings(text, Setting{"library.path", "q"}, Setting{"executions.docker.pids_limit", 5})
	require.NoError(t, err)
	assert.Contains(t, string(got), "# mine")
	assert.Contains(t, string(got), "# keep")
	want := decode(t, text)
	want["library"].(map[string]any)["path"] = "q"
	want["executions"] = map[string]any{"docker": map[string]any{"pids_limit": 5}}
	assert.Equal(t, want, decode(t, got))

	_, err = EditSettings([]byte("library: text\n"), Setting{"library.path", "q"})
	require.Error(t, err)
}

func TestSettings_ResolveAnchors(t *testing.T) {
	retireSettings(t)
	text := []byte("version: \"1.0\"\nlibrary: &old\n  path: p\n  repository: &r {url: https://example.com/l, branch: main}\ngit: *old\nagent:\n  <<: [*r, *old]\n  path: own\n")
	before := decode(t, text)

	reset, err := ResetSettings(text)
	require.NoError(t, err)
	after := decode(t, reset)
	assert.Equal(t, before["git"], after["git"])
	assert.Equal(t, before["agent"], after["agent"])
	assert.Equal(t, DefaultConfig.Library.Path, after["library"].(map[string]any)["path"])

	// Changing the anchored block must not change its users.
	edited, err := EditSettings(text, Setting{"library.path", "q"})
	require.NoError(t, err)
	before["library"].(map[string]any)["path"] = "q"
	after = decode(t, edited)
	assert.Equal(t, "p", after["git"].(map[string]any)["path"])
	assert.Equal(t, "q", after["library"].(map[string]any)["path"])
	assert.Equal(t, before["agent"], after["agent"])

	_, err = EditSettings([]byte("a: &a [*a]\n"), Setting{"library.path", "q"})
	require.Error(t, err, "an alias to itself must not loop")
}
