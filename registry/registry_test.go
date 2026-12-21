package registry

import (
	"strings"
	"testing"
)

type demoSteps struct{}

func TestValidateServices(t *testing.T) {
	RegisterServiceSteps("present", demoSteps{})
	if err := ValidateServices("present"); err != nil {
		t.Fatalf("registered service rejected: %v", err)
	}

	err := ValidateServices("present", "missing")
	if err == nil {
		t.Fatal("missing service accepted")
	}
	for _, want := range []string{"missing", "blank import", "tests/steps/service/missing"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
}
