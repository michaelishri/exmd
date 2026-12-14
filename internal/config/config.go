// Package config stores the tool's user preferences. It deliberately holds
// only plain values: interpretation (for example, turning a theme name into
// a palette) stays with the command layer.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v4"
)

// Config is the on-disk preference set.
type Config struct {
	Theme string `yaml:"theme,omitempty"`

	// SaveSessions turns automatic session snapshots off when false. Unset
	// means on.
	SaveSessions *bool `yaml:"save_sessions,omitempty"`

	// LoadEnvFile turns loading ./.env into block environments off when
	// false. Unset means on.
	LoadEnvFile *bool `yaml:"load_env_file,omitempty"`

	// WrapOutput wraps long output lines in a block's output instead of
	// letting them be scrolled sideways. Unset means off.
	WrapOutput *bool `yaml:"wrap_output,omitempty"`

	// AllowParallelRuns lets several executable blocks run at the same
	// time in the viewer. Unset means off: one block at a time.
	AllowParallelRuns *bool `yaml:"allow_parallel_runs,omitempty"`
}

// WrapOutputEnabled reports whether long output lines should wrap.
func (c Config) WrapOutputEnabled() bool {
	return c.WrapOutput != nil && *c.WrapOutput
}

// ParallelRunsEnabled reports whether the viewer may run several blocks
// at the same time.
func (c Config) ParallelRunsEnabled() bool {
	return c.AllowParallelRuns != nil && *c.AllowParallelRuns
}

// EnvFileEnabled reports whether the runner should load ./.env.
func (c Config) EnvFileEnabled() bool {
	return c.LoadEnvFile == nil || *c.LoadEnvFile
}

// SessionsEnabled reports whether the viewer should save sessions.
func (c Config) SessionsEnabled() bool {
	return c.SaveSessions == nil || *c.SaveSessions
}

// Dir returns the directory holding the tool's on-disk state: the config
// file and saved sessions. XDG_CONFIG_HOME wins when set, on every platform;
// otherwise os.UserConfigDir supplies the platform default.
func Dir() (string, error) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		var err error
		if base, err = os.UserConfigDir(); err != nil {
			return "", err
		}
	}
	return filepath.Join(base, "exmd"), nil
}

// Path returns the config file location.
func Path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.yaml"), nil
}

// Load reads the config. A missing file is not an error: defaults apply.
func Load() (Config, error) {
	path, err := Path()
	if err != nil {
		return Config{}, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Config{}, nil
	}
	if err != nil {
		return Config{}, err
	}
	var c Config
	if err := yaml.Unmarshal(data, &c); err != nil {
		return Config{}, fmt.Errorf("parse %s: %w", path, err)
	}
	return c, nil
}

// Save writes the config atomically, creating its parent directory when
// needed: a temporary file in the same directory is renamed into place, so
// a crash cannot leave a half-written config.
func Save(c Config) error {
	path, err := Path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
