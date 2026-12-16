package runtime

import (
	"reflect"
	"testing"
)

func TestMissingAgentDelegationIDsPreservesRequestedOrder(t *testing.T) {
	found := map[string]AgentDelegation{
		"delegation-2": {ID: "delegation-2", Status: "RUNNING"},
	}
	got := missingAgentDelegationIDs([]string{"delegation-1", "delegation-2", "delegation-1", ""}, found)
	want := []string{"delegation-1"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("missingAgentDelegationIDs() = %#v, want %#v", got, want)
	}
}

func TestMissingAgentDelegationIDsReturnsEmptyWhenAllPresent(t *testing.T) {
	found := map[string]AgentDelegation{
		"delegation-1": {ID: "delegation-1", Status: "COMPLETED"},
		"delegation-2": {ID: "delegation-2", Status: "FAILED"},
	}
	if got := missingAgentDelegationIDs([]string{"delegation-1", "delegation-2"}, found); len(got) != 0 {
		t.Fatalf("missingAgentDelegationIDs() = %#v, want no missing IDs", got)
	}
}
