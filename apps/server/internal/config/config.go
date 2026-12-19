// Package config defines the process configuration contract.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	ListenAddr     = "127.0.0.1:18872"
	FrontendOrigin = "http://127.0.0.1:5271"
)

// Config contains the stable, single-instance server settings.
type Config struct {
	ListenAddr            string
	AllowLAN              bool
	DataDir               string
	FrontendOrigin        string
	ReadOnlySideEffectQPS int
	DownloadConcurrency   int
	TaskRecoverInterval   time.Duration
	HTTPReadHeaderTimeout time.Duration
	HTTPReadTimeout       time.Duration
	HTTPWriteTimeout      time.Duration
	LogLevel              string
	LogMaxBytes           int64
}

// Overrides holds explicitly supplied CLI values.
type Overrides struct {
	ListenAddr  *string
	DataDir     *string
	RequireFile bool
}

// Default returns the supported local endpoint and its OS-specific development data directory.
func Default() Config {
	data := "/tmp/mpack-data"
	if runtime.GOOS == "windows" {
		data = filepath.Join(os.TempDir(), "mpack-data")
	}
	if root := os.Getenv("MPACK_DEV_ROOT"); filepath.IsAbs(root) {
		data = filepath.Join(root, "data")
	}
	return Config{ListenAddr: ListenAddr, DataDir: data, FrontendOrigin: FrontendOrigin,
		ReadOnlySideEffectQPS: 4, DownloadConcurrency: 4, TaskRecoverInterval: 30 * time.Second,
		HTTPReadHeaderTimeout: 5 * time.Second, HTTPReadTimeout: 30 * time.Second, HTTPWriteTimeout: 10 * time.Minute, LogLevel: "info"}
}

// DefaultPath returns the conventional per-user config file location, aligned
// with each OS's application-settings convention (调研结论见
// docs/active/user_check/排查确认记录.md #4：应用默认配置放 Roaming，不放 Documents）：
//
//	Windows: %APPDATA%\mPackStation\config.toml   (AppData\Roaming)
//	macOS:   ~/Library/Application Support/mPackStation/config.toml
//	Linux:   ~/.config/mpackstation/config.toml   (XDG_CONFIG_HOME)
//
// The file may not exist at all — that is normal. The path is only where Load
// looks by default; a missing file means "use built-in defaults".
func DefaultPath() string {
	if root := os.Getenv("MPACK_DEV_ROOT"); filepath.IsAbs(root) {
		return filepath.Join(root, "config", "config.toml")
	}
	base, err := os.UserConfigDir()
	if err != nil || strings.TrimSpace(base) == "" {
		return "" // 无用户配置目录的极端环境：退化为「没有默认配置文件」
	}
	dir := "mPackStation"
	if runtime.GOOS == "linux" {
		dir = "mpackstation" // XDG 惯例用小写
	}
	return filepath.Join(base, dir, "config.toml")
}

// Load resolves file, environment and explicit CLI values before interpreting
// or validating them. A superseded value never becomes effective.
func Load(path string, override Overrides) (Config, error) {
	values := map[string]string{}
	if path != "" {
		if err := readFileValues(path, values); err != nil && (override.RequireFile || !errors.Is(err, os.ErrNotExist)) {
			return Config{}, err
		}
	}
	for _, item := range os.Environ() {
		name, value, _ := strings.Cut(item, "=")
		if key, ok := strings.CutPrefix(name, "MPACK_"); ok && key != "DATA" {
			values[strings.ToLower(key)] = value
		}
	}
	if data, exists := os.LookupEnv("MPACK_DATA"); exists {
		if _, explicit := os.LookupEnv("MPACK_DATA_DIR"); !explicit {
			values["data_dir"] = data
		}
	}
	if override.ListenAddr != nil {
		values["listen_addr"] = *override.ListenAddr
	}
	if override.DataDir != nil {
		values["data_dir"] = *override.DataDir
	}
	c := Default()
	for key, value := range values {
		if err := c.apply(key, value); err != nil {
			return Config{}, fmt.Errorf("invalid %s: %w", key, err)
		}
	}
	if err := c.Validate(); err != nil {
		return Config{}, err
	}
	absDataDir, err := filepath.Abs(c.DataDir)
	if err != nil {
		return Config{}, fmt.Errorf("resolve data_dir: %w", err)
	}
	c.DataDir = filepath.Clean(absDataDir)
	return c, nil
}

func readFileValues(path string, values map[string]string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(stripComment(s.Text()))
		if line == "" || strings.HasPrefix(line, "[") {
			continue
		}
		name, value, found := strings.Cut(line, "=")
		if !found {
			return errors.New("config line must contain a key and a value")
		}
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "data" {
			name = "data_dir"
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && (value[0] == '"' || value[0] == 39) && value[0] == value[len(value)-1] {
			value = value[1 : len(value)-1]
		}
		values[name] = value
	}
	return s.Err()
}

func stripComment(line string) string {
	var quote rune
	for index, char := range line {
		switch {
		case quote != 0:
			if char == quote {
				quote = 0
			}
		case char == '"' || char == 39:
			quote = char
		case char == '#':
			return line[:index]
		}
	}
	return line
}

func (c *Config) apply(key, value string) error {
	invalidNumber := errors.New("expected an integer")
	invalidDuration := errors.New("expected a positive duration")
	switch key {
	case "listen_addr":
		c.ListenAddr = value
	case "data_dir":
		c.DataDir = value
	case "frontend_origin":
		c.FrontendOrigin = value
	case "allow_lan":
		flag, err := strconv.ParseBool(value)
		if err != nil {
			return errors.New("expected a boolean")
		}
		c.AllowLAN = flag
	case "readonly_side_effect_qps", "download_concurrency", "log_max_bytes":
		n, err := strconv.ParseInt(value, 10, strconv.IntSize)
		if err != nil {
			return invalidNumber
		}
		switch key {
		case "readonly_side_effect_qps":
			c.ReadOnlySideEffectQPS = int(n)
		case "download_concurrency":
			c.DownloadConcurrency = int(n)
		case "log_max_bytes":
			c.LogMaxBytes = n
		}
	case "task_recover_interval", "http_read_header_timeout", "http_read_timeout", "http_write_timeout":
		duration, err := time.ParseDuration(value)
		if err != nil || duration <= 0 {
			return invalidDuration
		}
		switch key {
		case "task_recover_interval":
			c.TaskRecoverInterval = duration
		case "http_read_header_timeout":
			c.HTTPReadHeaderTimeout = duration
		case "http_read_timeout":
			c.HTTPReadTimeout = duration
		case "http_write_timeout":
			c.HTTPWriteTimeout = duration
		}
	case "log_level":
		c.LogLevel = strings.ToLower(strings.TrimSpace(value))
	}
	return nil
}

// Validate rejects unsafe or unusable effective startup settings.
func (c Config) Validate() error {
	switch {
	case c.ListenAddr != ListenAddr:
		return fmt.Errorf("listen_addr must be %s", ListenAddr)
	case c.FrontendOrigin != FrontendOrigin:
		return fmt.Errorf("frontend_origin must be %s", FrontendOrigin)
	case c.AllowLAN:
		return errors.New("allow_lan is unavailable in the local single-user deployment")
	case strings.TrimSpace(c.DataDir) == "":
		return errors.New("data_dir is required")
	case c.ReadOnlySideEffectQPS < 1:
		return errors.New("readonly_side_effect_qps must be >= 1")
	case c.DownloadConcurrency < 1 || c.DownloadConcurrency > 16:
		return errors.New("download_concurrency must be between 1 and 16")
	case c.TaskRecoverInterval <= 0 || c.HTTPReadHeaderTimeout <= 0 || c.HTTPReadTimeout <= 0 || c.HTTPWriteTimeout <= 0:
		return errors.New("timeouts must be positive")
	case c.LogMaxBytes < 0:
		return errors.New("log_max_bytes must be >= 0")
	}
	switch c.LogLevel {
	case "", "error", "warn", "info", "debug":
	default:
		return errors.New("log_level must be error, warn, info or debug")
	}
	return nil
}
