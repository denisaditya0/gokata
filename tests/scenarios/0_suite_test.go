package features_test

import (
	"testing"

	_ "github.com/denisaditya0/gokata/tests/hooks"

	// Auto-generated: register all services
	_ "github.com/denisaditya0/gokata/tests/steps/service/auth"
	_ "github.com/denisaditya0/gokata/tests/steps/service/products"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestFeatures(t *testing.T) {
	// Both real and scan runs use Fail: suite.RunScenarios wraps each scenario
	// in InterceptSpecState during a scan, so a stray assertion is captured
	// instead of swallowed.
	RegisterFailHandler(Fail)
	RunSpecs(t, "Scenarios Suite")
}
