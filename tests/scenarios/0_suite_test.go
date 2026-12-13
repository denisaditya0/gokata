package features_test

import (
	"testing"

	_ "github.com/denisaditya0/gokata/tests/hooks"

	// Auto-generated: register all services
	_ "github.com/denisaditya0/gokata/tests/steps/service/auth"
	_ "github.com/denisaditya0/gokata/tests/steps/service/products"

	"github.com/denisaditya0/gokata/state"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestFeatures(t *testing.T) {
	if state.Recording() {
		// Safety net: in non-real runs a stray Gomega assertion must not abort
		// the suite. Validators record instead of asserting, but this guards
		// against raw Expect(...) calls added to steps later.
		RegisterFailHandler(func(message string, _ ...int) {})
	} else {
		RegisterFailHandler(Fail)
	}
	RunSpecs(t, "Scenarios Suite")
}
