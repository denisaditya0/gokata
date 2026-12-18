package httpx

import (
	"os"
	"sync"
	"time"

	"github.com/denisaditya0/gokata/config"
)

const (
	defaultBaseURL = "http://localhost:8080"
	defaultTimeout = 30 * time.Second
)

var (
	cfg     *config.Config
	cfgOnce sync.Once
)

// GetConfig returns the client config loaded from gokata.yml (config.yaml is
// accepted as a fallback name). BASE_URL overrides the file.
func GetConfig() *config.Config {
	cfgOnce.Do(func() {
		loaded, err := config.Load("")
		if err != nil || loaded == nil {
			loaded = &config.Config{BaseURL: defaultBaseURL, Timeout: "30s"}
		}
		if url := os.Getenv("BASE_URL"); url != "" {
			loaded.BaseURL = url
		}
		cfg = loaded
	})
	return cfg
}

func GetTimeout() time.Duration {
	return parseTimeout(GetConfig().Timeout)
}

func parseTimeout(value string) time.Duration {
	d, err := time.ParseDuration(value)
	if err != nil || d <= 0 {
		return defaultTimeout
	}
	return d
}
