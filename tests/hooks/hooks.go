package hooks

import (
	"fmt"
	"os"
	"strconv"

	"github.com/denisaditya0/gokata/checks"
	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/httpx"
	"github.com/denisaditya0/gokata/registry"
	"github.com/denisaditya0/gokata/state"
	. "github.com/onsi/ginkgo/v2"
)

// Suite setup is split the way Ginkgo's parallel model requires: phase 1 runs
// once on process 1, phase 2 runs on every process. Anything that must happen
// once (event stream, fixture read) lives in phase 1; per-process state is
// prepared in phase 2.
var _ = SynchronizedBeforeSuite(
	func() []byte {
		fmt.Println("🚀 Starting Test Suite")
		if err := registry.ValidateServices("auth", "products"); err != nil {
			Fail(err.Error())
		}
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

		return data
	},
	func(data []byte) {
		if events.Owner() != "runner" {
			// Parallel workers write their own stream; phase 2 of
			// SynchronizedAfterSuite folds them back into the base file.
			if base := events.Path(); base != "" && GinkgoParallelProcess() > 1 {
				_ = os.Setenv("GOKATA_EVENTS_FILE", base+"."+strconv.Itoa(GinkgoParallelProcess()))
			}
			if GinkgoParallelProcess() == 1 {
				events.EmitEvent(events.EventSuiteStart, map[string]interface{}{
					"mode": os.Getenv("DATA_MODE"),
					"name": os.Getenv("DATA_NAME"),
					"env":  os.Getenv("DATA_ENV"),
				})
			}
		}
		if len(data) > 0 {
			state.ParseTestData(data)
		}
	},
)

var _ = SynchronizedAfterSuite(
	func() {
		httpx.CloseHTTPConnections()
		if events.Owner() != "runner" && GinkgoParallelProcess() != 1 {
			events.CloseEvents()
		}
	},
	func() {
		if events.Owner() != "runner" {
			fmt.Println("✅ Finished Test Suite")
			events.EmitEvent(events.EventSuiteEnd, nil)
			events.CloseEvents()
			if base := events.Path(); base != "" {
				_ = events.Merge(base)
			}
		}
	},
)
