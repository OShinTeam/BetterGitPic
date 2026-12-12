package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const (
	MethodGitHub = "github"
	MethodGit    = "git"
)

// Config is the persisted application configuration.
type Config struct {
	// Repository
	Owner     string `json:"owner"`
	Repo      string `json:"repo"`
	Branch    string `json:"branch"`
	Path      string `json:"path"`
	Token     string `json:"token"`
	Method    string `json:"method"`
	RemoteURL string `json:"remoteUrl"`
	Username  string `json:"username"`

	// Links and network
	RawTemplate string `json:"rawTemplate"`
	ProxyPrefix string `json:"proxyPrefix"`
	HTTPProxy   string `json:"httpProxy"`

	// Naming
	NamePreset   string `json:"namePreset"`
	NameTemplate string `json:"nameTemplate"`

	// Image processing
	Quality      int    `json:"quality"`
	MaxEdge      int    `json:"maxEdge"`
	ConvertWebP  bool   `json:"convertWebP"`
	AnimatedWebM bool   `json:"animatedWebM"`
	VideoMaxEdge int    `json:"videoMaxEdge"`
	VideoCRF     int    `json:"videoCRF"`
	FFmpegPath   string `json:"ffmpegPath"`
	SkipIfLarger bool   `json:"skipIfLarger"`

	CommitMessage string `json:"commitMessage"`
}

func Default() Config {
	return Config{
		Branch:        "main",
		Path:          "images",
		Method:        MethodGitHub,
		Username:      "x-access-token",
		RawTemplate:   "https://raw.githubusercontent.com/{owner}/{repo}/{branch}/{path}",
		NamePreset:    "hash",
		NameTemplate:  "{hash12}.{ext}",
		Quality:       82,
		MaxEdge:       1920,
		ConvertWebP:   true,
		AnimatedWebM:  true,
		VideoMaxEdge:  800,
		VideoCRF:      32,
		SkipIfLarger:  true,
		CommitMessage: "chore: upload {count} image(s) via BetterGitPic",
	}
}

// Dir returns the directory that stores BetterGitPic configuration.
func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "BetterGitPic"), nil
}

// Path returns the configuration file path.
func Path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// Load reads the configuration, filling in defaults for missing fields.
func Load() (Config, error) {
	path, err := Path()
	if err != nil {
		return Default(), err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Default(), err
	}
	cfg := Default()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Default(), err
	}
	cfg.normalize()
	return cfg, nil
}

// Save writes the configuration atomically.
func Save(cfg Config) error {
	cfg.normalize()
	dir, err := Dir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, "config-*.json")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	return os.Rename(name, filepath.Join(dir, "config.json"))
}

func (c *Config) normalize() {
	if strings.TrimSpace(c.Branch) == "" {
		c.Branch = "main"
	}
	if c.Method != MethodGit {
		c.Method = MethodGitHub
	}
	if strings.TrimSpace(c.RawTemplate) == "" {
		c.RawTemplate = Default().RawTemplate
	}
	if strings.TrimSpace(c.NameTemplate) == "" {
		c.NameTemplate = Default().NameTemplate
	}
	if strings.TrimSpace(c.Username) == "" {
		c.Username = "x-access-token"
	}
	if c.Quality < 1 || c.Quality > 100 {
		c.Quality = Default().Quality
	}
	if c.VideoCRF < 4 {
		c.VideoCRF = Default().VideoCRF
	}
	if c.VideoMaxEdge < 0 {
		c.VideoMaxEdge = 0
	}
	c.Path = strings.Trim(strings.ReplaceAll(c.Path, "\\", "/"), "/")
}

// Remote returns the git remote URL, deriving it from owner/repo when needed.
func (c Config) Remote() string {
	if strings.TrimSpace(c.RemoteURL) != "" {
		return strings.TrimSpace(c.RemoteURL)
	}
	if c.Owner == "" || c.Repo == "" {
		return ""
	}
	return "https://github.com/" + c.Owner + "/" + c.Repo + ".git"
}
