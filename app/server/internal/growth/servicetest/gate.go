// Package servicetest 提供 growth 域的测试替身，供本域与下游域（content 等）的
// 测试共用。
//
// 跨域共用一个桩实现而不是各域各抄一份：GateService 的方法集会随门控规则演进，
// 副本迟早与接口漂移，而漂移只在编译时才暴露。
package servicetest

import (
	"context"

	"feedchamber/internal/growth/service"
	"feedchamber/internal/model"
)

// StubGateService 只实现测试用到的求值路径：固定返回一个动作。
type StubGateService struct {
	Decision service.GateDecision
}

var _ service.GateService = (*StubGateService)(nil)

func (s *StubGateService) Evaluate(context.Context, string, service.GateInput) (service.GateDecision, error) {
	return s.Decision, nil
}

func (s *StubGateService) EnforceRateLimit(context.Context, service.GateDecision, service.GateInput) error {
	return nil
}

func (s *StubGateService) ListRules(context.Context) ([]model.GateRule, error) { return nil, nil }
func (s *StubGateService) SaveRule(context.Context, *model.GateRule, string) error {
	return nil
}
func (s *StubGateService) DeleteRule(context.Context, string) error { return nil }
func (s *StubGateService) ListDomainDefaults(context.Context) ([]model.GateDomainDefault, error) {
	return nil, nil
}
func (s *StubGateService) SaveDomainDefault(context.Context, string, string) error { return nil }
func (s *StubGateService) Simulate(context.Context, service.GateSimulateInput) (service.GateDecision, error) {
	return s.Decision, nil
}
func (s *StubGateService) StartSyncSubscriber(context.Context) error { return nil }
