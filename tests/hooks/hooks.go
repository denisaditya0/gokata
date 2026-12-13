package hooks

import (
	"fmt"
	"os"

	"github.com/denisaditya0/gokata/checks"
	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/httpx"
	"github.com/denisaditya0/gokata/registry"
	"github.com/denisaditya0/gokata/state"
	. "github.com/onsi/ginkgo/v2"
)

var _ = SynchronizedBeforeSuite(
	func() []byte {
		fmt.Println("🚀 Starting Test Suite")
		registry.ValidateServices("auth", "products")
		checks.InitMode()
		events.InitEvents()

		mode := os.Getenv("DATA_MODE")
		name := os.Getenv("DATA_NAME")
		env := os.Getenv("DATA_ENV")

		if mode == "" || name == "" || env == "" {
			fmt.Println("⚠️  No test data config (DATA_MODE/DATA_NAME/DATA_ENV), running without test data")
			return nil
		}

		path := fmt.Sprintf("tests/data/%s/%s/%s.yaml", mode, name, env)
		data := state.ReadTestDataFile(path)
		fmt.Printf("📂 Loaded test data: %s\n", path)

		events.EmitEvent(events.EventSuiteStart, map[string]interface{}{
			"mode": mode, "name": name, "env": env,
		})

		return data
	},
	func(data []byte) {
		if len(data) > 0 {
			state.ParseTestData(data)
		}
	},
)

var _ = AfterSuite(func() {
	fmt.Println("✅ Finished Test Suite")
	events.EmitEvent(events.EventSuiteEnd, nil)
	events.CloseEvents()
	httpx.CloseHTTPConnections()
})
