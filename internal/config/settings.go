package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Settings are the choices made with the command line, such as the default
// company picked at login. They are kept next to the session cache and only
// apply when the matching TIIME_* environment variable is not set.
type Settings struct {
	CompanyID int64 `json:"company_id,omitempty"`
}

// settingsPath returns the settings file of a mode, next to its session cache.
func settingsPath(
	tokenCache string,
	mode string,
) string {
	name := "settings.json"
	if mode == ModeExpert {
		name = "settings-expert.json"
	}

	return filepath.Join(filepath.Dir(tokenCache), name)
}

// LoadSettings reads the settings file. A missing file yields empty settings.
func LoadSettings(
	path string,
) (Settings, error) {
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Settings{}, nil
	}
	if err != nil {
		return Settings{}, fmt.Errorf(
			"reading settings: %w",
			err,
		)
	}

	var settings Settings
	if err := json.Unmarshal(content, &settings); err != nil {
		return Settings{}, fmt.Errorf(
			"decoding settings %s: %w",
			path,
			err,
		)
	}

	return settings, nil
}

// SaveSettings writes the settings file.
func SaveSettings(
	path string,
	settings Settings,
) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf(
			"creating settings directory: %w",
			err,
		)
	}

	content, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}

	if err := os.WriteFile(path, append(content, '\n'), 0o600); err != nil {
		return fmt.Errorf(
			"writing settings: %w",
			err,
		)
	}

	return nil
}
