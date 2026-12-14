package runtime

import (
	"net"
	"net/url"
	"strings"
)

func authorizationScopesOverlap(left, right AuthorizationTarget) bool {
	leftType := strings.ToUpper(strings.TrimSpace(left.TargetType))
	rightType := strings.ToUpper(strings.TrimSpace(right.TargetType))
	leftValue := strings.ToLower(strings.TrimSpace(left.NormalizedValue))
	rightValue := strings.ToLower(strings.TrimSpace(right.NormalizedValue))

	if isDomainAuthorizationType(leftType) && isDomainAuthorizationType(rightType) {
		return domainAuthorizationContains(leftValue, rightValue) ||
			domainAuthorizationContains(rightValue, leftValue)
	}
	if isDomainAuthorizationType(leftType) && isURLAuthorizationType(rightType) {
		parsed, err := url.Parse(rightValue)
		return err == nil && domainAuthorizationContains(leftValue, strings.ToLower(parsed.Hostname()))
	}
	if isURLAuthorizationType(leftType) && isDomainAuthorizationType(rightType) {
		parsed, err := url.Parse(leftValue)
		return err == nil && domainAuthorizationContains(rightValue, strings.ToLower(parsed.Hostname()))
	}
	if isIPAuthorizationType(leftType) && isIPAuthorizationType(rightType) {
		leftNetwork, leftOK := authorizationNetwork(leftType, leftValue)
		rightNetwork, rightOK := authorizationNetwork(rightType, rightValue)
		if !leftOK || !rightOK {
			return leftValue == rightValue
		}
		return leftNetwork.Contains(rightNetwork.IP) || rightNetwork.Contains(leftNetwork.IP)
	}
	if isURLAuthorizationType(leftType) && isURLAuthorizationType(rightType) {
		leftURL, leftErr := url.Parse(leftValue)
		rightURL, rightErr := url.Parse(rightValue)
		if leftErr != nil || rightErr != nil || !strings.EqualFold(leftURL.Host, rightURL.Host) {
			return false
		}
		return authorizationPathContains(leftURL.EscapedPath(), rightURL.EscapedPath()) ||
			authorizationPathContains(rightURL.EscapedPath(), leftURL.EscapedPath())
	}
	return leftType == rightType && leftValue == rightValue
}

func isDomainAuthorizationType(value string) bool {
	return value == "DOMAIN" || value == "SUBDOMAIN"
}

func isURLAuthorizationType(value string) bool {
	return value == "URL" || value == "API_ENDPOINT"
}

func isIPAuthorizationType(value string) bool {
	return value == "IP" || value == "CIDR"
}

func domainAuthorizationContains(parent, candidate string) bool {
	parent = strings.TrimSuffix(strings.ToLower(parent), ".")
	candidate = strings.TrimSuffix(strings.ToLower(candidate), ".")
	return candidate == parent || strings.HasSuffix(candidate, "."+parent)
}

func authorizationNetwork(scopeType, value string) (*net.IPNet, bool) {
	if scopeType == "CIDR" {
		_, network, err := net.ParseCIDR(value)
		return network, err == nil
	}
	ip := net.ParseIP(value)
	if ip == nil {
		return nil, false
	}
	bits := 128
	if ip.To4() != nil {
		bits = 32
	}
	return &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)}, true
}

func authorizationPathContains(parent, candidate string) bool {
	if parent == "" {
		parent = "/"
	}
	if candidate == "" {
		candidate = "/"
	}
	return candidate == parent || strings.HasPrefix(candidate, strings.TrimSuffix(parent, "/")+"/")
}

func effectiveAuthorizationTargets(included, excluded []AuthorizationTarget) []string {
	result := make([]string, 0, len(included))
	for _, allowed := range included {
		blocked := false
		for _, denied := range excluded {
			if authorizationScopesOverlap(allowed, denied) {
				blocked = true
				break
			}
		}
		if !blocked {
			result = append(result, authorizationTargetReference(allowed))
		}
	}
	return result
}
