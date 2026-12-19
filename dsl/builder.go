// Package dsl is the fluent keyword interface: Hit().FromService().WithCondition().
// It resolves a declarative step against the keyword registry and executes it.
package dsl

import (
	"fmt"
	"reflect"

	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/registry"
	"github.com/denisaditya0/gokata/state"
	"github.com/onsi/ginkgo/v2"
)

type StepBuilder struct {
	endpoint string
	service  string
}

func Hit(endpoint string) *StepBuilder {
	return &StepBuilder{endpoint: endpoint}
}

func (s *StepBuilder) FromService(service string) *StepBuilder {
	s.service = service
	return s
}

func (s *StepBuilder) WithCondition(condition string) {
	s.execute(condition)
}

func (s *StepBuilder) Execute(condition string) interface{} {
	return s.execute(condition)
}

func (s *StepBuilder) execute(condition string) interface{} {
	stepName := fmt.Sprintf("hit %s from %s with condition %s", s.endpoint, s.service, condition)
	ref := state.StepRef{
		Name: stepName, Service: s.service,
		Endpoint: s.endpoint, Condition: condition,
	}
	if state.IsReal() {
		ginkgo.By(stepName)
	}
	state.SetCurrentStepRef(ref)
	events.EmitEvent(events.EventStep, ref)

	svc, exists := registry.Lookup(s.service)
	if !exists {
		panic(fmt.Sprintf("Service '%s' not registered", s.service))
	}

	funcName := "Execute" + registry.ToPascalCase(s.endpoint)
	method := svc.MethodByName(funcName)
	if !method.IsValid() {
		panic(fmt.Sprintf("Method '%s' not found in service '%s'", funcName, s.service))
	}

	// Steps run in every mode. In dry-run the HTTP layer is stubbed and
	// validators record instead of asserting, so we still capture the full
	// validation surface without touching the network.
	results := method.Call([]reflect.Value{reflect.ValueOf(condition)})
	if len(results) > 0 {
		return results[0].Interface()
	}
	return nil
}
