package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestValidate exercises (*Config).Validate against the current schema
// (NewConfig with Library.Repository).
func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		config  *Config
		wantErr bool
		errMsg  string
	}{
		{
			name: "valid config",
			config: &Config{
				Version: "1.0",
				Library: &LibraryConfig{
					Path: ".ddx/plugins/ddx",
					Repository: &RepositoryConfig{
						URL:    "https://github.com/test/repo",
						Branch: "main",
					},
				},
			},
			wantErr: false,
		},
		{
			name: "valid config without library block",
			config: &Config{
				Version: "1.0",
			},
			wantErr: false,
		},
		{
			name: "missing version",
			config: &Config{
				Library: &LibraryConfig{
					Repository: &RepositoryConfig{
						URL:    "https://github.com/test/repo",
						Branch: "main",
					},
				},
			},
			wantErr: true,
			errMsg:  "version is required",
		},
		{
			name: "missing library repository URL",
			config: &Config{
				Version: "1.0",
				Library: &LibraryConfig{
					Repository: &RepositoryConfig{
						Branch: "main",
					},
				},
			},
			wantErr: true,
			errMsg:  "library repository URL is required",
		},
		{
			name: "missing library repository branch",
			config: &Config{
				Version: "1.0",
				Library: &LibraryConfig{
					Repository: &RepositoryConfig{
						URL: "https://github.com/test/repo",
					},
				},
			},
			wantErr: true,
			errMsg:  "library repository branch is required",
		},
		{
			name: "multiple errors",
			config: &Config{
				Library: &LibraryConfig{
					Repository: &RepositoryConfig{},
				},
			},
			wantErr: true,
			errMsg:  "configuration errors found",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.config.Validate()
			if tt.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.errMsg)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}
