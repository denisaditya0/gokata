package httpx

import (
	"os"
	"sync"
	"time"

	"github.com/denisaditya0/gokata/config"
)

const defaultTimeout = 30 * time.Second

var (
	cfg     *config.Config
	cfgErr  error
	cfgOnce sync.Once
)

// GetConfig returns the client config loaded from gokata.yml (config.yaml is
// accepted as a fallback name). BASE_URL overrides the file.
func GetConfig() *config.Config {
	cfgOnce.Do(func() {
		loaded, err := config.Load("")
		if err != nil || loaded == nil {
			cfgErr = err
			loaded = &config.Config{Timeout: "30s"}
		}
		if url := os.Getenv("BASE_URL"); url != "" {
			loaded.BaseURL = url
		}
		cfg = loaded
	})
	return cfg
}

// ConfigError reports why gokata.yml fell back to defaults, if it did.
func ConfigError() error { return cfgErr }

func GetTimeout() time.Duration {
	return parseTimeout(GetConfig().Timeout)
}

func parseTimeout(value string) time.Duration {
	return parsePositiveDuration(value, defaultTimeout)
}

func parsePositiveDuration(value string, fallback time.Duration) time.Duration {
	d, err := time.ParseDuration(value)
	if err != nil || d <= 0 {
		return fallback
	}
	return d
}
