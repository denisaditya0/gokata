package hooks

import (
	"sync"
)

var (
	mu        sync.RWMutex
	providers []ConfigProvider
)

// Config is a simplified version of the config.Config struct for use in providers.
// Explicit-set flags let ApplyProviders merge only the fields a provider
// actually sets, leaving zero-value (default) fields unchanged.
type Config struct {
	Suite           string
	BaseURL         string
	Timeout         string
	Retry           int
	RetrySet        bool // explicit flag: only overwrite Retry when true
	RetryBase       string
	RetryMaxDelay   string
	RetryJitter     *float64
	HTTPLog         *bool
	MaxBodyBytes    int64
	MaxBodyBytesSet bool // explicit flag: only overwrite MaxBodyBytes when true
	Cookies         bool
	Proxy           string
	TLS             TLSConfig
	TLSSet          bool // explicit flag: only merge TLS fields when true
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
// Explicit-set flags let ApplyProviders merge only the fields a provider actually sets,
// leaving zero-value (default) fields unchanged.
type HTTPTransportConfig struct {
	MaxIdleConns           int
	MaxIdleConnsSet        bool // explicit flag: only overwrite when true
	IdleConnTimeout        string
	TLSHandshakeTimeout    string
	ExpectContinueTimeout  string
	MaxIdleConnsPerHost    int
	MaxIdleConnsPerHostSet bool // explicit flag: only overwrite when true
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
		Suite:         c.Suite,
		BaseURL:       c.BaseURL,
		Timeout:       c.Timeout,
		Retry:         c.Retry,
		RetrySet:      c.RetrySet,
		RetryBase:     c.RetryBase,
		RetryMaxDelay: c.RetryMaxDelay,
		RunContext:    c.RunContext,
	}

	if c.RetryJitter != nil {
		clone.RetryJitter = new(float64)
		*clone.RetryJitter = *c.RetryJitter
	}

	if c.HTTPLog != nil {
		clone.HTTPLog = new(bool)
		*clone.HTTPLog = *c.HTTPLog
	}

	// Preserve the base MaxBodyBytes; the explicit-set flag controls whether
	// a provider can overwrite it in ApplyProviders.
	clone.MaxBodyBytes = c.MaxBodyBytes

	clone.Cookies = c.Cookies
	clone.Proxy = c.Proxy

	// Copy TLS config
	clone.TLS = c.TLS
	clone.TLSSet = c.TLSSet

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
			// Deep-copy the Enum slice so provider merges don't share memory.
			enumCopy := make([]string, len(v.Enum))
			copy(enumCopy, v.Enum)
			clone.Labels[k] = LabelRule{Enum: enumCopy, Pattern: v.Pattern}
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

// GetProviders returns all registered configuration providers. The returned
// slice is a copy; mutating it does not affect the registry.
func GetProviders() []ConfigProvider {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]ConfigProvider, len(providers))
	copy(out, providers)
	return out
}

// ResetProviders clears all registered providers. Useful for testing.
func ResetProviders() {
	mu.Lock()
	defer mu.Unlock()
	providers = nil
}

// ApplyProviders loads all registered providers and merges their configuration
// with the base config. Providers are called in registration order.
// Only explicitly-set fields from providers overwrite the base config;
// zero-value (default) fields are left unchanged so that a provider that sets
// only BaseURL does not clobber other base settings (Retry, MaxBodyBytes, etc.).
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
		// Only overwrite fields that are explicitly set by the provider.
		// Per-field checks ensure a provider that sets BaseURL alone does not
		// zero-out Retry, MaxBodyBytes, HTTPTransport defaults, etc.
		if providerConfig.BaseURL != "" {
			result.BaseURL = providerConfig.BaseURL
		}
		if providerConfig.Timeout != "" {
			result.Timeout = providerConfig.Timeout
		}
		// Only set Retry if the provider explicitly provides a value;
		// Go's int zero value is 0, which would otherwise unconditionally
		// overwrite any base Retry setting.
		if providerConfig.RetrySet {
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
		if providerConfig.MaxBodyBytesSet {
			result.MaxBodyBytes = providerConfig.MaxBodyBytes
		}
		if providerConfig.Cookies {
			result.Cookies = providerConfig.Cookies
		}
		if providerConfig.Proxy != "" {
			result.Proxy = providerConfig.Proxy
		}
		// Merge TLS: apply provider TLS settings when any TLS file or the
		// InsecureSkipVerify flag is explicitly set. Previously the merge only
		// applied when a CA/Cert/Key path was set, ignoring InsecureSkipVerify.
		if providerConfig.TLSSet {
			if providerConfig.TLS.CAFile != "" {
				result.TLS.CAFile = providerConfig.TLS.CAFile
			}
			if providerConfig.TLS.CertFile != "" {
				result.TLS.CertFile = providerConfig.TLS.CertFile
			}
			if providerConfig.TLS.KeyFile != "" {
				result.TLS.KeyFile = providerConfig.TLS.KeyFile
			}
			if providerConfig.TLS.InsecureSkipVerify {
				result.TLS.InsecureSkipVerify = true
			}
		}
		if len(providerConfig.ServiceBaseURLs) > 0 {
			if result.ServiceBaseURLs == nil {
				result.ServiceBaseURLs = make(map[string]string)
			}
			for k, v := range providerConfig.ServiceBaseURLs {
				result.ServiceBaseURLs[k] = v
			}
		}
		// Merge ServiceHosts: dedupe by (Name, BaseURL) to avoid repeated entries.
		if len(providerConfig.ServiceHosts) > 0 {
			result.ServiceHosts = mergeServiceHosts(result.ServiceHosts, providerConfig.ServiceHosts)
		}
		if len(providerConfig.Database) > 0 {
			if result.Database == nil {
				result.Database = make(map[string]DatabaseConfig)
			}
			for k, v := range providerConfig.Database {
				result.Database[k] = v
			}
		}
		if providerConfig.HTTPTransport.MaxIdleConnsSet {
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
		if providerConfig.HTTPTransport.MaxIdleConnsPerHostSet {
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

// mergeServiceHosts merges two ServiceHostConfig slices, deduplicating by
// (Name, BaseURL). Later entries (from newer providers) override earlier ones
// when they share the same name and base URL.
func mergeServiceHosts(existing, incoming []ServiceHostConfig) []ServiceHostConfig {
	// Index existing by (Name, BaseURL) to detect duplicates.
	indexed := make(map[[2]string]int) // key -> index in existing
	for i, h := range existing {
		key := [2]string{h.Name, h.BaseURL}
		indexed[key] = i
	}

	result := make([]ServiceHostConfig, 0, len(existing)+len(incoming))
	// Add all existing entries.
	result = append(result, existing...)

	for _, h := range incoming {
		key := [2]string{h.Name, h.BaseURL}
		if _, ok := indexed[key]; ok {
			// Duplicate: replace the existing entry with the incoming one.
			idx := indexed[key]
			result[idx] = h
		} else {
			// New entry: append.
			result = append(result, h)
		}
	}
	return result
}
