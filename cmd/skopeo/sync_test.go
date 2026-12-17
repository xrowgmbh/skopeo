package main

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.podman.io/image/v5/types"
	"go.yaml.in/yaml/v4"
)

var _ yaml.Unmarshaler = (*tlsVerifyConfig)(nil)

func TestTLSVerifyConfig(t *testing.T) {
	type container struct { // An example of a larger config file
		TLSVerify tlsVerifyConfig `yaml:"tls-verify"`
	}

	for _, c := range []struct {
		input    string
		expected tlsVerifyConfig
	}{
		{
			input:    `tls-verify: true`,
			expected: tlsVerifyConfig{skip: types.OptionalBoolFalse},
		},
		{
			input:    `tls-verify: false`,
			expected: tlsVerifyConfig{skip: types.OptionalBoolTrue},
		},
		{
			input:    `not-a-tls-verify-field: ""`,
			expected: tlsVerifyConfig{skip: types.OptionalBoolUndefined},
		},
	} {
		config := container{}
		err := yaml.Load([]byte(c.input), &config)
		require.NoError(t, err, c.input)
		assert.Equal(t, c.expected, config.TLSVerify, c.input)
	}

	// Invalid input
	config := container{}
	err := yaml.Load([]byte(`tls-verify: "not a valid bool"`), &config)
	assert.Error(t, err)
}

func TestSync(t *testing.T) {
	// Invalid command-line arguments
	for _, args := range [][]string{
		{},
		{"a1"},
		{"a1", "a2", "a3"},
	} {
		out, err := runSkopeo(append([]string{"sync"}, args...)...)
		assertTestFailed(t, out, err, "exactly two arguments expected")
	}

	// FIXME: Much more test coverage
	// Actual feature tests exist in integration and systemtest
}

func TestImagesToCopyFromRegistry(t *testing.T) {
	for _, cfg := range []registrySyncConfig{
		{Images: map[string][]string{"invalid name": {"latest"}}},
		{Images: map[string][]string{"repo:latest": {"v1"}}},
		{Images: map[string][]string{"repo": {"latest", "v{REDIS_VERSION}"}}},
		{ImagesByTagRegex: map[string]string{"repo": "["}},
		{ImagesBySemver: map[string]string{"repo": "invalid"}},
		{ImagesByTagRegex: map[string]string{"invalid name": ".*"}},
		{ImagesBySemver: map[string]string{"invalid name": ">=1"}},
	} {
		descs, err := imagesToCopyFromRegistry("example.com", cfg, types.SystemContext{})
		assert.Error(t, err, "%#v", cfg)
		assert.Empty(t, descs, "%#v", cfg)
	}

	const digest = "sha256:0000000000000000000000000000000011111111111111111111111111111111"
	cfg := registrySyncConfig{Images: map[string][]string{"repo": {"latest", digest}}}
	descs, err := imagesToCopyFromRegistry("example.com", cfg, types.SystemContext{})
	require.NoError(t, err)
	require.Len(t, descs, 1)
	require.Len(t, descs[0].ImageRefs, 2)
	assert.Equal(t, "example.com/repo:latest", descs[0].ImageRefs[0].DockerReference().String())
	assert.Equal(t, "example.com/repo@"+digest, descs[0].ImageRefs[1].DockerReference().String())
}

// TestSyncTLSPrecedence validates the interactions of tls-verify in YAML and --src-tls-verify in the CLI.
func TestSyncTLSPrecedence(t *testing.T) {
	for _, tt := range []struct {
		cli            string
		yaml           string
		wantSkip       types.OptionalBool
		wantDaemonSkip bool
	}{
		{"--src-tls-verify=false", `# nothing`, types.OptionalBoolTrue, true},
		{"--src-tls-verify=true", `# nothing`, types.OptionalBoolFalse, false},
		{"", `# nothing`, types.OptionalBoolUndefined, false},
		{"--src-tls-verify=false", "tls-verify: true", types.OptionalBoolFalse, false},
		{"--src-tls-verify=true", "tls-verify: false", types.OptionalBoolTrue, true},
	} {
		t.Run(fmt.Sprintf("%#v + %q", tt.cli, tt.yaml), func(t *testing.T) {
			opts := fakeImageOptions(t, "src-", true, []string{}, []string{tt.cli})
			sourceCtx, err := opts.newSystemContext()
			require.NoError(t, err)
			var cfg registrySyncConfig
			err = yaml.Load(fmt.Appendf(nil, `
%s
images:
  repo: # Specifying an explicit repo+tag avoids imagesToCopyFromRegistry trying to contact the registry.
    - latest
`, tt.yaml,
			), &cfg)
			require.NoError(t, err)

			descs, err := imagesToCopyFromRegistry("example.com", cfg, *sourceCtx)
			require.NoError(t, err)
			require.NotEmpty(t, descs)
			ctx := descs[0].Context
			require.NotNil(t, ctx)
			assert.Equal(t, tt.wantSkip, ctx.DockerInsecureSkipTLSVerify)
			assert.Equal(t, tt.wantDaemonSkip, ctx.DockerDaemonInsecureSkipTLSVerify)
		})
	}
}
