package provider

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"time"
)

// URLPolicy controls provider destinations. The zero-value production policy
// rejects private and local addresses while retaining explicit system proxies.
type URLPolicy struct {
	AllowPrivateNetworks bool
	AllowedHosts         []string
	Resolver             interface {
		LookupIPAddr(context.Context, string) ([]net.IPAddr, error)
	}
}

// Validate checks a URL before every request and redirect.
func (p URLPolicy) Validate(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("provider URL must use http or https")
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if len(p.AllowedHosts) != 0 {
		allowed := false
		for _, item := range p.AllowedHosts {
			item = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(item)), ".")
			if host == item || strings.HasSuffix(host, "."+item) {
				allowed = true
				break
			}
		}
		if !allowed {
			return fmt.Errorf("provider URL host is not allowed")
		}
	}
	if ip := net.ParseIP(host); ip != nil && !p.AllowPrivateNetworks && restrictedIP(ip) {
		return fmt.Errorf("provider URL resolves to a local or private address")
	}
	return nil
}

// HTTPClient builds a client with URL and connection-destination checks.
// Explicit environment proxies remain enabled; the configured proxy itself is
// trusted as a local user choice, while the requested URL is still validated.
func (p URLPolicy) HTTPClient(timeout time.Duration, base *http.Client) *http.Client {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	if base == nil {
		base = &http.Client{}
	}
	client := *base
	if current, ok := base.Transport.(policyRoundTripper); ok && samePolicy(current.policy, p) {
		client.Timeout = timeout
		client.CheckRedirect = redirectPolicy(p, base.CheckRedirect)
		return &client
	}
	var transport *http.Transport
	if current, ok := base.Transport.(*http.Transport); ok {
		transport = current.Clone()
	} else if base.Transport == nil {
		transport = http.DefaultTransport.(*http.Transport).Clone()
	} else {
		if !p.AllowPrivateNetworks {
			client.Transport = rejectUnverifiableTransport{}
		} else {
			client.Transport = policyRoundTripper{policy: p, next: base.Transport}
		}
	}
	if transport != nil {
		if transport.DialTLS != nil || transport.DialTLSContext != nil {
			client.Transport = rejectUnverifiableTransport{}
		} else {
			proxy := transport.Proxy
			transport.Proxy = func(req *http.Request) (*url.URL, error) {
				selected, err := proxyForRequest(proxy, req)
				if err != nil || selected == nil {
					return selected, err
				}
				proxyAddr := selected.Host
				if _, _, splitErr := net.SplitHostPort(proxyAddr); splitErr != nil {
					port := selected.Port()
					if port == "" {
						if selected.Scheme == "https" {
							port = "443"
						} else {
							port = "80"
						}
					}
					proxyAddr = net.JoinHostPort(selected.Hostname(), port)
				}
				*req = *req.WithContext(context.WithValue(req.Context(), selectedProxyKey{}, proxyAddr))
				return selected, nil
			}
			transport.DialContext = p.dialContext()
			client.Transport = policyRoundTripper{policy: p, next: transport}
		}
	}
	client.Timeout = timeout
	client.CheckRedirect = redirectPolicy(p, base.CheckRedirect)
	return &client
}

func redirectPolicy(p URLPolicy, previous func(*http.Request, []*http.Request) error) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if err := p.Validate(req.URL.String()); err != nil {
			return err
		}
		if previous != nil {
			return previous(req, via)
		}
		if len(via) >= 10 {
			return fmt.Errorf("stopped after 10 redirects")
		}
		return nil
	}
}

func samePolicy(a, b URLPolicy) bool {
	if a.AllowPrivateNetworks != b.AllowPrivateNetworks || !reflect.DeepEqual(a.Resolver, b.Resolver) || len(a.AllowedHosts) != len(b.AllowedHosts) {
		return false
	}
	for i := range a.AllowedHosts {
		if a.AllowedHosts[i] != b.AllowedHosts[i] {
			return false
		}
	}
	return true
}

type policyRoundTripper struct {
	policy URLPolicy
	next   http.RoundTripper
}
type selectedProxyKey struct{}

func proxyForRequest(proxy func(*http.Request) (*url.URL, error), req *http.Request) (*url.URL, error) {
	if proxy == nil {
		return nil, nil
	}
	return proxy(req)
}

type rejectUnverifiableTransport struct{}

func (rejectUnverifiableTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, fmt.Errorf("provider policy cannot verify a custom transport destination")
}

func (r policyRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := r.policy.Validate(req.URL.String()); err != nil {
		return nil, err
	}
	if !r.policy.AllowPrivateNetworks {
		if err := r.policy.validateResolvedHost(req.Context(), req.URL.Hostname()); err != nil {
			return nil, err
		}
	}
	return r.next.RoundTrip(req)
}

func (p URLPolicy) dialContext() func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		if p.AllowPrivateNetworks {
			return (&net.Dialer{}).DialContext(ctx, network, address)
		}
		if selected, _ := ctx.Value(selectedProxyKey{}).(string); selected != "" {
			proxyHost, proxyPort, splitErr := net.SplitHostPort(selected)
			if splitErr == nil && strings.EqualFold(proxyHost, host) && proxyPort == port {
				return (&net.Dialer{}).DialContext(ctx, network, address)
			}
		}
		ips, err := p.resolver().LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		var lastErr error
		for _, candidate := range ips {
			if restrictedIP(candidate.IP) {
				continue
			}
			conn, dialErr := (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(candidate.IP.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, fmt.Errorf("provider host resolved only to local or private addresses")
	}
}

func (p URLPolicy) validateResolvedHost(ctx context.Context, host string) error {
	if ip := net.ParseIP(host); ip != nil {
		if restrictedIP(ip) {
			return fmt.Errorf("provider URL resolves to a local or private address")
		}
		return nil
	}
	ips, err := p.resolver().LookupIPAddr(ctx, host)
	if err != nil {
		return fmt.Errorf("provider host DNS validation failed: %w", err)
	}
	if len(ips) == 0 {
		return fmt.Errorf("provider host resolved to no addresses")
	}
	for _, ip := range ips {
		if restrictedIP(ip.IP) {
			return fmt.Errorf("provider URL resolves to a local or private address")
		}
	}
	return nil
}

func (p URLPolicy) resolver() interface {
	LookupIPAddr(context.Context, string) ([]net.IPAddr, error)
} {
	if p.Resolver != nil {
		return p.Resolver
	}
	return net.DefaultResolver
}
func restrictedIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast()
}
