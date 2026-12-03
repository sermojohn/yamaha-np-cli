// Package config reads and writes the yamaha-np config file: the last
// receiver address used, the user's named network (stream URL) stations and
// the user's named FM frequencies (the tuner local store).
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// EnvPath is the environment variable that overrides the config file path.
const EnvPath = "YAMAHA_NP_CONFIG"

// Config is the content of the config file.
type Config struct {
	Host string `json:"host,omitempty"`
	// YouTubeCookiesBrowser is the browser yt-dlp reads YouTube cookies
	// from for "stream relay" (its --cookies-from-browser).
	YouTubeCookiesBrowser string       `json:"youtube_cookies_browser,omitempty"`
	Stations              []Station    `json:"stations"`
	LocalStore            []LocalEntry `json:"localstore"`
}

// LocalEntry is a named FM frequency in MHz.
type LocalEntry struct {
	Name string  `json:"name"`
	Freq float64 `json:"freq"`
}

// Station is a named internet radio stream URL.
type Station struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Path returns the config file path: $YAMAHA_NP_CONFIG, or
// <user config dir>/yamaha-np/config.json.
func Path(getenv func(string) string) (string, error) {
	if p := getenv(EnvPath); p != "" {
		return p, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("cannot locate the config directory (set %s): %w", EnvPath, err)
	}
	return filepath.Join(dir, "yamaha-np", "config.json"), nil
}

// Load reads the config file. A missing file is an empty config.
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &Config{Stations: []Station{}, LocalStore: []LocalEntry{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("config file %s is not valid JSON: %w", path, err)
	}
	if c.Stations == nil {
		c.Stations = []Station{}
	}
	if c.LocalStore == nil {
		c.LocalStore = []LocalEntry{}
	}
	return &c, nil
}

// Save writes the config file atomically, creating its directory.
func (c *Config) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Find returns the index of the station called name (case-insensitive), or -1.
func (c *Config) Find(name string) int {
	for i, s := range c.Stations {
		if strings.EqualFold(s.Name, name) {
			return i
		}
	}
	return -1
}

// SetStation adds a station or replaces the URL of the one with that name.
// It reports whether an existing station was replaced.
func (c *Config) SetStation(name, url string) (replaced bool) {
	if i := c.Find(name); i >= 0 {
		c.Stations[i] = Station{Name: name, URL: url}
		return true
	}
	c.Stations = append(c.Stations, Station{Name: name, URL: url})
	return false
}

// RemoveStation removes the station called name and reports whether it existed.
func (c *Config) RemoveStation(name string) bool {
	i := c.Find(name)
	if i < 0 {
		return false
	}
	c.Stations = append(c.Stations[:i], c.Stations[i+1:]...)
	return true
}

// Names lists the station names in order.
func (c *Config) Names() []string {
	out := make([]string, len(c.Stations))
	for i, s := range c.Stations {
		out[i] = s.Name
	}
	return out
}

// FindLocal returns the index of the local store entry called name
// (case-insensitive), or -1.
func (c *Config) FindLocal(name string) int {
	for i, e := range c.LocalStore {
		if strings.EqualFold(e.Name, name) {
			return i
		}
	}
	return -1
}

// SetLocal adds a local store entry or replaces the frequency of the one with
// that name. It reports whether an existing entry was replaced.
func (c *Config) SetLocal(name string, freq float64) (replaced bool) {
	e := LocalEntry{Name: name, Freq: freq}
	if i := c.FindLocal(name); i >= 0 {
		c.LocalStore[i] = e
		return true
	}
	c.LocalStore = append(c.LocalStore, e)
	return false
}

// RemoveLocal removes the local store entry called name and reports whether
// it existed.
func (c *Config) RemoveLocal(name string) bool {
	i := c.FindLocal(name)
	if i < 0 {
		return false
	}
	c.LocalStore = append(c.LocalStore[:i], c.LocalStore[i+1:]...)
	return true
}

// LocalNames lists the local store entry names in order.
func (c *Config) LocalNames() []string {
	out := make([]string, len(c.LocalStore))
	for i, e := range c.LocalStore {
		out[i] = e.Name
	}
	return out
}
