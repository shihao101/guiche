package modelgateway

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func ValidateBaseURL(protocol Protocol, raw string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed == nil {
		return nil, errors.New("provider Base URL is invalid")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("provider Base URL must not contain user information, query parameters, or fragments")
	}
	if parsed.Hostname() == "" {
		return nil, errors.New("provider Base URL must contain a host")
	}
	if parsed.Scheme != "https" {
		if protocol != ProtocolOllama || parsed.Scheme != "http" || !isLoopbackHost(parsed.Hostname()) {
			return nil, errors.New("external model providers require HTTPS; plain HTTP is allowed only for loopback Ollama")
		}
	}
	if protocol != ProtocolOpenAICompatible && protocol != ProtocolAnthropic &&
		protocol != ProtocolGemini && protocol != ProtocolOllama {
		return nil, errors.New("unsupported model provider protocol")
	}
	if ip := net.ParseIP(parsed.Hostname()); ip != nil {
		if protocol == ProtocolOllama && parsed.Scheme == "http" {
			if !ip.IsLoopback() {
				return nil, errors.New("HTTP Ollama Base URL must use a loopback address")
			}
		} else if !isPublicIP(ip) {
			return nil, errors.New("external model provider host must use a public IP address")
		}
	}
	return parsed, nil
}

func NewProviderHTTPClient(protocol Protocol, baseURL string) (*http.Client, error) {
	parsed, err := ValidateBaseURL(protocol, baseURL)
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy:                 nil,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		IdleConnTimeout:       60 * time.Second,
		MaxIdleConns:          16,
		MaxIdleConnsPerHost:   4,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, fmt.Errorf("invalid provider socket address: %w", err)
			}
			allowedLoopback := protocol == ProtocolOllama && parsed.Scheme == "http" && isLoopbackHost(host)
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, fmt.Errorf("resolve provider host: %w", err)
			}
			if len(ips) == 0 {
				return nil, errors.New("provider host resolved to no addresses")
			}
			for _, item := range ips {
				if allowedLoopback {
					if !item.IP.IsLoopback() {
						return nil, errors.New("loopback Ollama host resolved to a non-loopback address")
					}
				} else if !isPublicIP(item.IP) {
					return nil, errors.New("provider host resolved to a non-public network address")
				}
			}
			var lastErr error
			for _, item := range ips {
				conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(item.IP.String(), port))
				if dialErr == nil {
					return conn, nil
				}
				lastErr = dialErr
			}
			return nil, fmt.Errorf("connect to provider host: %w", lastErr)
		},
	}
	return &http.Client{
		Transport: transport,
		Timeout:   45 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}, nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func isPublicIP(ip net.IP) bool {
	if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil {
		denied := []string{
			"0.0.0.0/8", "100.64.0.0/10", "169.254.0.0/16",
			"192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15",
			"198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
		}
		for _, block := range denied {
			_, subnet, _ := net.ParseCIDR(block)
			if subnet.Contains(ip4) {
				return false
			}
		}
		return true
	}
	// IPv6 documentation, unique-local, multicast and transition ranges are excluded.
	deniedV6 := []string{"2001:db8::/32", "fc00::/7", "ff00::/8", "2001::/23"}
	for _, block := range deniedV6 {
		_, subnet, _ := net.ParseCIDR(block)
		if subnet.Contains(ip) {
			return false
		}
	}
	return true
}

func endpoint(base *url.URL, suffix string) string {
	copyURL := *base
	copyURL.Path = strings.TrimRight(base.Path, "/") + "/" + strings.TrimLeft(suffix, "/")
	copyURL.RawPath = ""
	return copyURL.String()
}

func defaultPort(parsed *url.URL) string {
	if parsed.Port() != "" {
		return parsed.Port()
	}
	if parsed.Scheme == "https" {
		return "443"
	}
	return strconv.Itoa(80)
}
