// Package provider provides a mechanism for external configuration providers
// to register and merge their configuration with the base config.
package provider

import (
	"sync"
)

var (
	mu        sync.RWMutex
	providers []ConfigProvider
)

// Config is a simplified version of the config.Config struct for use in providers.
type Config struct {
	Suite           string
	BaseURL         string
	Timeout         string
	Retry           int
	RetryBase       string
	RetryMaxDelay   string
	RetryJitter     *float64
	HTTPLog         *bool
	MaxBodyBytes    int64
	Cookies         bool
	Proxy           string
	TLS             TLSConfig
	ServiceBaseURLs map[string]string
	ServiceHosts    []ServiceHostConfig
	Database        map[string]DatabaseConfig
	HTTPTransport   HTTPTransportConfig
	RunContext      string
	Labels          map[string]LabelRule
	Events          EventsConfig
	Data            DataConfig
	Authoring       AuthoringConfig
	Extra           map[string]any
	Plugins         map[string]map[string]any
}

// TLSConfig is a simplified version of the config.TLSConfig struct.
type TLSConfig struct {
	CAFile             string
	CertFile           string
	KeyFile            string
	InsecureSkipVerify bool
}

// LabelRule is a simplified version of the config.LabelRule struct.
type LabelRule struct {
	Enum    []string
	Pattern string
}

// EventsConfig is a simplified version of the config.EventsConfig struct.
type EventsConfig struct {
	Owner string
}

// DataConfig is a simplified version of the config.DataConfig struct.
type DataConfig struct {
	Source string
}

// AuthoringConfig is a simplified version of the config.AuthoringConfig struct.
type AuthoringConfig struct {
	Source string
}

// DatabaseConfig is a simplified version of the config.DatabaseConfig struct.
type DatabaseConfig struct {
	Driver          string
	DSN             string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime string
	ConnMaxIdleTime string
	PingTimeout     string
}

// HTTPTransportConfig is a simplified version of the config.HTTPTransportConfig struct.
type HTTPTransportConfig struct {
	MaxIdleConns        int
	IdleConnTimeout     string
	TLSHandshakeTimeout string
	ExpectContinueTimeout string
	MaxIdleConnsPerHost int
}

// ServiceHostConfig is a simplified version of the config.ServiceHostConfig struct.
type ServiceHostConfig struct {
	Name     string
	BaseURL  string
	Timeout  string
	Priority int
}

// Clone creates a deep copy of the Config.
func (c *Config) Clone() *Config {
	if c == nil {
		return nil
	}
	
	clone := &Config{
		Suite:           c.Suite,
		BaseURL:         c.BaseURL,
		Timeout:         c.Timeout,
		Retry:           c.Retry,
		RetryBase:       c.RetryBase,
		RetryMaxDelay:   c.RetryMaxDelay,
		RunContext:      c.RunContext,
	}
	
	if c.RetryJitter != nil {
		clone.RetryJitter = new(float64)
		*clone.RetryJitter = *c.RetryJitter
	}
	
	if c.HTTPLog != nil {
		clone.HTTPLog = new(bool)
		*clone.HTTPLog = *c.HTTPLog
	}
	
	if c.MaxBodyBytes >= 0 {
		clone.MaxBodyBytes = c.MaxBodyBytes
	}
	
	clone.Cookies = c.Cookies
	clone.Proxy = c.Proxy
	
	// Copy TLS config
	clone.TLS = c.TLS
	
	// Copy maps
	if len(c.ServiceBaseURLs) > 0 {
		clone.ServiceBaseURLs = make(map[string]string)
		for k, v := range c.ServiceBaseURLs {
			clone.ServiceBaseURLs[k] = v
		}
	}
	
	if len(c.ServiceHosts) > 0 {
		clone.ServiceHosts = make([]ServiceHostConfig, len(c.ServiceHosts))
		copy(clone.ServiceHosts, c.ServiceHosts)
	}
	
	if len(c.Database) > 0 {
		clone.Database = make(map[string]DatabaseConfig)
		for k, v := range c.Database {
			clone.Database[k] = v
		}
	}
	
	// Copy HTTP transport config
	clone.HTTPTransport = c.HTTPTransport
	
	if len(c.Labels) > 0 {
		clone.Labels = make(map[string]LabelRule)
		for k, v := range c.Labels {
			clone.Labels[k] = v
		}
	}
	
	clone.Events = c.Events
	clone.Data = c.Data
	clone.Authoring = c.Authoring
	
	// Copy extension points
	if len(c.Extra) > 0 {
		clone.Extra = make(map[string]any)
		for k, v := range c.Extra {
			clone.Extra[k] = v
		}
	}
	
	if len(c.Plugins) > 0 {
		clone.Plugins = make(map[string]map[string]any)
		for k, v := range c.Plugins {
			clone.Plugins[k] = make(map[string]any)
			for nk, nv := range v {
				clone.Plugins[k][nk] = nv
			}
		}
	}
	
	return clone
}

// ConfigProvider is a function that provides additional configuration.
// It can be used to load configuration from external sources like
// environment variables, secret managers, or dynamic configuration systems.
type ConfigProvider func() (*Config, error)

// RegisterProvider adds a configuration provider that will be called
// when loading configuration. Providers are called in the order they
// were registered.
func RegisterProvider(provider ConfigProvider) {
	mu.Lock()
	defer mu.Unlock()
	providers = append(providers, provider)
}

// GetProviders returns all registered configuration providers.
func GetProviders() []ConfigProvider {
	mu.RLock()
	defer mu.Unlock()
	return providers
}

// ResetProviders clears all registered providers. Useful for testing.
func ResetProviders() {
	mu.Lock()
	defer mu.Unlock()
	providers = nil
}

// ApplyProviders loads all registered providers and merges their configuration
// with the base config. Providers are called in registration order.
func ApplyProviders(base *Config) (*Config, error) {
	if base == nil {
		base = &Config{}
	}
	
	result := base.Clone()
	
	for _, provider := range GetProviders() {
		providerConfig, err := provider()
		if err != nil {
			return nil, err
		}
		
		// Merge provider config with base config
		if providerConfig.BaseURL != "" {
			result.BaseURL = providerConfig.BaseURL
		}
		if providerConfig.Timeout != "" {
			result.Timeout = providerConfig.Timeout
		}
		if providerConfig.Retry >= 0 {
			result.Retry = providerConfig.Retry
		}
		if providerConfig.RetryBase != "" {
			result.RetryBase = providerConfig.RetryBase
		}
		if providerConfig.RetryMaxDelay != "" {
			result.RetryMaxDelay = providerConfig.RetryMaxDelay
		}
		if providerConfig.RetryJitter != nil {
			result.RetryJitter = providerConfig.RetryJitter
		}
		if providerConfig.HTTPLog != nil {
			result.HTTPLog = providerConfig.HTTPLog
		}
		if providerConfig.MaxBodyBytes >= 0 {
			result.MaxBodyBytes = providerConfig.MaxBodyBytes
		}
		if providerConfig.Cookies {
			result.Cookies = providerConfig.Cookies
		}
		if providerConfig.Proxy != "" {
			result.Proxy = providerConfig.Proxy
		}
		if providerConfig.TLS.CAFile != "" || providerConfig.TLS.CertFile != "" || providerConfig.TLS.KeyFile != "" {
			result.TLS = providerConfig.TLS
		}
		if len(providerConfig.ServiceBaseURLs) > 0 {
			if result.ServiceBaseURLs == nil {
				result.ServiceBaseURLs = make(map[string]string)
			}
			for k, v := range providerConfig.ServiceBaseURLs {
				result.ServiceBaseURLs[k] = v
			}
		}
		if len(providerConfig.ServiceHosts) > 0 {
			result.ServiceHosts = append(result.ServiceHosts, providerConfig.ServiceHosts...)
		}
		if len(providerConfig.Database) > 0 {
			if result.Database == nil {
				result.Database = make(map[string]DatabaseConfig)
			}
			for k, v := range providerConfig.Database {
				result.Database[k] = v
			}
		}
		if providerConfig.HTTPTransport.MaxIdleConns >= 0 {
			result.HTTPTransport.MaxIdleConns = providerConfig.HTTPTransport.MaxIdleConns
		}
		if providerConfig.HTTPTransport.IdleConnTimeout != "" {
			result.HTTPTransport.IdleConnTimeout = providerConfig.HTTPTransport.IdleConnTimeout
		}
		if providerConfig.HTTPTransport.TLSHandshakeTimeout != "" {
			result.HTTPTransport.TLSHandshakeTimeout = providerConfig.HTTPTransport.TLSHandshakeTimeout
		}
		if providerConfig.HTTPTransport.ExpectContinueTimeout != "" {
			result.HTTPTransport.ExpectContinueTimeout = providerConfig.HTTPTransport.ExpectContinueTimeout
		}
		if providerConfig.HTTPTransport.MaxIdleConnsPerHost >= 0 {
			result.HTTPTransport.MaxIdleConnsPerHost = providerConfig.HTTPTransport.MaxIdleConnsPerHost
		}
		if providerConfig.RunContext != "" {
			result.RunContext = providerConfig.RunContext
		}
		if len(providerConfig.Labels) > 0 {
			if result.Labels == nil {
				result.Labels = make(map[string]LabelRule)
			}
			for k, v := range providerConfig.Labels {
				result.Labels[k] = v
			}
		}
		if providerConfig.Events.Owner != "" {
			result.Events = providerConfig.Events
		}
		if providerConfig.Data.Source != "" {
			result.Data = providerConfig.Data
		}
		if providerConfig.Authoring.Source != "" {
			result.Authoring = providerConfig.Authoring
		}
	}
	
	return result, nil
}
