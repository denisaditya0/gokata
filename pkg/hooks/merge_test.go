package hooks

import (
	"testing"
)

func TestApplyProvidersPreservesUnsetBaseFields(t *testing.T) {
	ResetProviders()
	t.Cleanup(ResetProviders)
	RegisterProvider(func() (*Config, error) {
		// Provider sets only BaseURL; Retry and MaxBodyBytes stay zero.
		return &Config{BaseURL: "https://provider.example.com"}, nil
	})
	base := &Config{BaseURL: "https://base.example.com", Retry: 3, MaxBodyBytes: 5 << 20}
	merged, err := ApplyProviders(base)
	if err != nil {
		t.Fatal(err)
	}
	if merged.Retry != 3 {
		t.Errorf("merged.Retry = %d, want 3 (provider did not set Retry)", merged.Retry)
	}
	if merged.MaxBodyBytes != 5<<20 {
		t.Errorf("merged.MaxBodyBytes = %d, want %d (provider did not set MaxBodyBytes)", merged.MaxBodyBytes, int64(5<<20))
	}
	if merged.BaseURL != "https://provider.example.com" {
		t.Errorf("merged.BaseURL = %q, want provider value", merged.BaseURL)
	}
}

func TestApplyProvidersExplicitSetWins(t *testing.T) {
	ResetProviders()
	t.Cleanup(ResetProviders)
	retry := 7
	maxBody := int64(1 << 20)
	RegisterProvider(func() (*Config, error) {
		return &Config{
			BaseURL:         "https://provider.example.com",
			Retry:           retry,
			RetrySet:        true,
			MaxBodyBytes:    maxBody,
			MaxBodyBytesSet: true,
		}, nil
	})
	base := &Config{BaseURL: "https://base.example.com", Retry: 3, MaxBodyBytes: 5 << 20}
	merged, err := ApplyProviders(base)
	if err != nil {
		t.Fatal(err)
	}
	if merged.Retry != retry {
		t.Errorf("merged.Retry = %d, want %d (provider set Retry)", merged.Retry, retry)
	}
	if merged.MaxBodyBytes != maxBody {
		t.Errorf("merged.MaxBodyBytes = %d, want %d (provider set MaxBodyBytes)", merged.MaxBodyBytes, maxBody)
	}
}

func TestApplyProvidersTLSInsecureSkipVerify(t *testing.T) {
	ResetProviders()
	t.Cleanup(ResetProviders)
	RegisterProvider(func() (*Config, error) {
		return &Config{TLS: TLSConfig{InsecureSkipVerify: true}, TLSSet: true}, nil
	})
	merged, err := ApplyProviders(&Config{})
	if err != nil {
		t.Fatal(err)
	}
	if !merged.TLS.InsecureSkipVerify {
		t.Error("merged.TLS.InsecureSkipVerify = false, want true (provider set TLSSet)")
	}
}

func TestApplyProvidersServiceHostsDedupe(t *testing.T) {
	ResetProviders()
	t.Cleanup(ResetProviders)
	RegisterProvider(func() (*Config, error) {
		return &Config{ServiceHosts: []ServiceHostConfig{
			{Name: "billing", BaseURL: "https://billing1.example.com", Priority: 1},
			{Name: "billing", BaseURL: "https://billing2.example.com", Priority: 2},
		}}, nil
	})
	RegisterProvider(func() (*Config, error) {
		// Same name+base_url as the first entry: replaces it, keeps one copy.
		return &Config{ServiceHosts: []ServiceHostConfig{
			{Name: "billing", BaseURL: "https://billing1.example.com", Priority: 9},
		}}, nil
	})
	merged, err := ApplyProviders(&Config{})
	if err != nil {
		t.Fatal(err)
	}
	if len(merged.ServiceHosts) != 2 {
		t.Fatalf("len(merged.ServiceHosts) = %d, want 2", len(merged.ServiceHosts))
	}
	if merged.ServiceHosts[0].Priority != 9 {
		t.Errorf("merged.ServiceHosts[0].Priority = %d, want 9 (later provider overrides)", merged.ServiceHosts[0].Priority)
	}
}

func TestGetProvidersReturnsCopy(t *testing.T) {
	ResetProviders()
	t.Cleanup(ResetProviders)
	RegisterProvider(func() (*Config, error) { return &Config{}, nil })
	got := GetProviders()
	got = append(got, func() (*Config, error) { return nil, nil })
	if len(GetProviders()) != 1 {
		t.Errorf("GetProviders() length changed after mutating the returned slice: %d, want 1", len(GetProviders()))
	}
}

func TestCloneDeepCopiesLabelEnum(t *testing.T) {
	c := &Config{Labels: map[string]LabelRule{
		"kind": {Enum: []string{"smoke", "e2e"}},
	}}
	clone := c.Clone()
	clone.Labels["kind"].Enum[0] = "mutated"
	if c.Labels["kind"].Enum[0] != "smoke" {
		t.Errorf("Clone shares LabelRule.Enum: base = %q, want %q", c.Labels["kind"].Enum[0], "smoke")
	}
}
