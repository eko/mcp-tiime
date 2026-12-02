package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadDefaultCompany(
	t *testing.T,
) {
	testCases := []struct {
		name          string
		env           string
		saved         int64
		mode          string
		wantCompanyID int64
	}{
		{
			name: "no default company when nothing is configured",
		},
		{
			name:          "uses the company saved by the command line",
			saved:         1001,
			wantCompanyID: 1001,
		},
		{
			name:          "the environment wins over the saved company",
			env:           "2002",
			saved:         1001,
			wantCompanyID: 2002,
		},
		{
			name:          "each mode has its own settings",
			saved:         1001,
			mode:          ModeExpert,
			wantCompanyID: 0,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("TIIME_TOKEN_CACHE", "")
			t.Setenv("TIIME_MODE", testCase.mode)
			t.Setenv("TIIME_COMPANY_ID", testCase.env)

			clientSettings := filepath.Join(home, ".config", "mcp-tiime", "settings.json")
			if testCase.saved != 0 {
				require.NoError(t, SaveSettings(clientSettings, Settings{CompanyID: testCase.saved}))
			}

			cfg, err := Load()
			require.NoError(t, err)

			assert.Equal(t, testCase.wantCompanyID, cfg.CompanyID)
			if testCase.mode == ModeExpert {
				assert.Equal(t, filepath.Join(home, ".config", "mcp-tiime", "settings-expert.json"), cfg.SettingsPath)
				return
			}
			assert.Equal(t, clientSettings, cfg.SettingsPath)
		})
	}
}

func TestSettingsFile(
	t *testing.T,
) {
	path := filepath.Join(t.TempDir(), "nested", "settings.json")

	settings, err := LoadSettings(path)
	require.NoError(t, err)
	assert.Equal(t, Settings{}, settings)

	require.NoError(t, SaveSettings(path, Settings{CompanyID: 42}))

	settings, err = LoadSettings(path)
	require.NoError(t, err)
	assert.Equal(t, Settings{CompanyID: 42}, settings)

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	require.NoError(t, os.WriteFile(path, []byte("{"), 0o600))
	_, err = LoadSettings(path)
	require.ErrorContains(t, err, "decoding settings")
}
