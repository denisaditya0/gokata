package hooks

import (
	"errors"
	"testing"
)

func TestConfigProvider(t *testing.T) {
	// Reset providers for test isolation
	ResetProviders()
	
	// Register a test provider
	RegisterProvider(func() (*Config, error) {
		return &Config{
			BaseURL: "https://provider.example.com",
			ServiceBaseURLs: map[string]string{
				"provider-service": "https://provider-service.example.com",
			},
			Database: map[string]DatabaseConfig{
				"provider-db": {
					Driver: "postgres",
					DSN:    "postgres://user:pass@localhost/provider",
				},
			},
		}, nil
	})
	
	// Create base config
	base := &Config{
		BaseURL: "https://base.example.com",
		ServiceBaseURLs: map[string]string{
			"base-service": "https://base-service.example.com",
		},
	}
	
	// Apply providers
	merged, err := ApplyProviders(base)
	if err != nil {
		t.Fatalf("ApplyProviders failed: %v", err)
	}
	
	// Check that base values are preserved
	if merged.BaseURL != "https://provider.example.com" {
		t.Errorf("BaseURL = %s, want https://provider.example.com", merged.BaseURL)
	}
	
	// Check that both service base URLs are present
	if len(merged.ServiceBaseURLs) != 2 {
		t.Errorf("ServiceBaseURLs count = %d, want 2", len(merged.ServiceBaseURLs))
	}
	if merged.ServiceBaseURLs["base-service"] != "https://base-service.example.com" {
		t.Errorf("base-service URL = %s, want https://base-service.example.com", merged.ServiceBaseURLs["base-service"])
	}
	if merged.ServiceBaseURLs["provider-service"] != "https://provider-service.example.com" {
		t.Errorf("provider-service URL = %s, want https://provider-service.example.com", merged.ServiceBaseURLs["provider-service"])
	}
	
	// Check that database config is merged
	if len(merged.Database) != 1 {
		t.Errorf("Database count = %d, want 1", len(merged.Database))
	}
	if merged.Database["provider-db"].Driver != "postgres" {
		t.Errorf("provider-db driver = %s, want postgres", merged.Database["provider-db"].Driver)
	}
}

func TestConfigProviderError(t *testing.T) {
	// Reset providers for test isolation
	ResetProviders()
	
	// Register a failing provider
	RegisterProvider(func() (*Config, error) {
		return nil, errors.New("provider error")
	})
	
	// Apply providers should fail
	_, err := ApplyProviders(&Config{})
	if err == nil {
		t.Fatal("ApplyProviders should have failed")
	}
	if err.Error() != "provider error" {
		t.Errorf("ApplyProviders error = %v, want provider error", err)
	}
}