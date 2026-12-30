package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
)

// Settings stores user preferences persisted across launches.
type Settings struct {
	Theme       string `json:"theme,omitempty"`        // "system", "light", "dark"
	Lang        string `json:"lang,omitempty"`         // "en", "zh"
	AutoRefresh *bool  `json:"auto_refresh,omitempty"` // nil means default (true)
	Host        string `json:"host,omitempty"`         // last selected Docker daemon endpoint
}

// DefaultSettingsPath returns the platform-standard settings file path
// (e.g. ~/Library/Application Support/dockhand/settings.json on macOS,
// ~/.config/dockhand/settings.json on Linux).
func DefaultSettingsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return ""
	}
	return filepath.Join(dir, "dockhand", "settings.json")
}

// LoadSettings reads settings from path; missing or invalid files return zero Settings.
func LoadSettings(path string) Settings {
	if strings.TrimSpace(path) == "" {
		return Settings{}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return Settings{}
	}
	var s Settings
	if err := json.Unmarshal(b, &s); err != nil {
		return Settings{}
	}
	return s
}

// SaveSettings writes s atomically to path using a temp file and rename.
func SaveSettings(path string, s Settings) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func parseThemeSource(s string) mygo.ThemeSource {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "light":
		return mygo.ThemeLight
	case "dark":
		return mygo.ThemeDark
	default:
		return mygo.ThemeSystem
	}
}

func (a *App) persistSettings() {
	if strings.TrimSpace(a.settingsPath) == "" {
		return
	}
	ar := a.autoRefresh.Peek()
	_ = SaveSettings(a.settingsPath, Settings{
		Theme:       string(a.themeSource.Peek()),
		Lang:        a.lang.Peek(),
		AutoRefresh: &ar,
		Host:        a.Host(),
	})
}
