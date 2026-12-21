package suite

import (
	"testing"

	reg "github.com/denisaditya0/gokata/registry"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type orderedSteps struct{}

var (
	orderedRan        []string
	orderedContainers []string
)

func (orderedSteps) ExecuteFirst(string) {
	orderedRan = append(orderedRan, "first")
	orderedContainers = append(orderedContainers, CurrentSpecReport().ContainerHierarchyTexts...)
}

func (orderedSteps) ExecuteSecond(string) {
	orderedRan = append(orderedRan, "second")
	orderedContainers = append(orderedContainers, CurrentSpecReport().ContainerHierarchyTexts...)
}

func init() {
	reg.RegisterServiceSteps("ordered-demo", orderedSteps{})
}

func TestRunOrderedScenariosSuite(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "RunOrderedScenarios Suite")
}

var _ = Describe("ordered registration", func() {
	RunOrderedScenarios("ordered-demo", []Scenario{
		{Name: "second", Steps: []Step{{Endpoint: "second", Service: "ordered-demo", Condition: "success"}}},
		{Name: "first", Steps: []Step{{Endpoint: "first", Service: "ordered-demo", Condition: "success"}}},
	})
})

var _ = AfterSuite(func() {
	Expect(orderedRan).To(Equal([]string{"second", "first"}), "specs must keep declaration order")
	Expect(orderedContainers).To(ContainElement("ordered-demo"), "scenarios must sit inside the service container")
})
