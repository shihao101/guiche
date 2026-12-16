package skillruntime

import "testing"

func TestAdminLimitsExposeOperatorConfiguredValues(t *testing.T) {
	admin := &Admin{limits: RegistryLimits{
		MaxSkillFileBytes:  4096,
		MaxSkillContextBytes: 8192,
		MaxSkillsPerAgent:  3,
	}}
	if got := admin.Limits(); got != (RegistryLimits{MaxSkillFileBytes: 4096, MaxSkillContextBytes: 8192, MaxSkillsPerAgent: 3}) {
		t.Fatalf("Limits() = %+v; want configured Registry limits", got)
	}
}

func TestAdminLimitsPreserveZeroAsUnlimited(t *testing.T) {
	admin := &Admin{}
	if got := admin.Limits(); got != (RegistryLimits{}) {
		t.Fatalf("zero-value Limits() = %+v; want zero/unlimited semantics", got)
	}
}
