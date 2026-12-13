package features_test

import (
	"os"
	"testing"

	_ "github.com/denisaditya0/gokata/tests/hooks"

	// Auto-generated: register all services
	_ "github.com/denisaditya0/gokata/tests/steps/service/auth"
	_ "github.com/denisaditya0/gokata/tests/steps/service/products"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestFeatures(t *testing.T) {
	if os.Getenv("DRY_RUN") == "true" || os.Getenv("LIST_MODE") == "true" {
		// Safety net: in scan/dry-run modes, a stray Gomega assertion must never
		// abort the suite. Reporters normally prevent assertions from running,
		// but this guards against future raw Expect(...) calls in steps.
		RegisterFailHandler(func(message string, _ ...int) {})
	} else {
		RegisterFailHandler(Fail)
	}
	RunSpecs(t, "Scenarios Suite")
}
