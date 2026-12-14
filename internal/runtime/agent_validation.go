package runtime

import (
	"errors"
	"strings"
)

var (
	ErrCapabilityNotAllowed = errors.New("Agent requested a capability not approved for this Task")
	ErrTargetNotAuthorized  = errors.New("Agent requested a target outside the current Task and authorization scope")
)

func (w *AgentTaskWorker) targetsStillAuthorized(task AgentTaskContext) bool {
	allowed := make(map[string]struct{}, len(task.AuthorizationScopes))
	for _, included := range task.AuthorizationScopes {
		blocked := false
		for _, excluded := range task.ExcludedScopes {
			if authorizationScopesOverlap(included, excluded) {
				blocked = true
				break
			}
		}
		if !blocked {
			allowed[authorizationTargetReference(included)] = struct{}{}
		}
	}
	if len(allowed) == 0 || len(task.Task.TargetRefs) == 0 {
		return false
	}
	for _, target := range task.Task.TargetRefs {
		if _, ok := allowed[strings.TrimSpace(target)]; !ok {
			return false
		}
	}
	return true
}

func containsString(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}
