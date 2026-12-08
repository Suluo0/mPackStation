package provider

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestNetworkPolicyRejectsPrivateAddressesByDefault(t *testing.T) {
	for _, raw := range []string{"http://127.0.0.1/file.jar", "http://192.168.1.10/file.jar", "http://[::1]/file.jar"} {
		if err := (URLPolicy{}).Validate(raw); err == nil {
			t.Errorf("Validate(%q) accepted a local/private address", raw)
		}
	}
}

type fixedResolver struct{ addresses []net.IPAddr }

func (r fixedResolver) LookupIPAddr(context.Context, string) ([]net.IPAddr, error) {
	return r.addresses, nil
}

func TestNetworkPolicyRejectsPrivateDNSResultsBeforeDial(t *testing.T) {
	policy := URLPolicy{Resolver: fixedResolver{addresses: []net.IPAddr{{IP: net.ParseIP("10.0.0.8")}}}}
	client := policy.HTTPClient(0, nil)
	_, err := client.Get("http://manifest.example/package.zip")
	if err == nil || !strings.Contains(err.Error(), "local or private") {
		t.Fatalf("private DNS result error = %v, want rejection before dialing", err)
	}
}

func TestNetworkPolicyRejectsCustomTLSDialer(t *testing.T) {
	transport := &http.Transport{DialTLSContext: func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("bypass") }}
	client := (URLPolicy{}).HTTPClient(0, &http.Client{Transport: transport})
	_, err := client.Get("https://example.com/")
	if err == nil || !strings.Contains(err.Error(), "cannot verify") {
		t.Fatalf("custom TLS dialer error = %v, want fail-closed transport rejection", err)
	}
}

func TestNetworkPolicyProxyExceptionIsBoundToSelectedProxy(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	defer proxy.Close()
	proxyURL, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	policy := URLPolicy{}
	base := &http.Client{Transport: &http.Transport{Proxy: func(*http.Request) (*url.URL, error) { return proxyURL, nil }}}
	resp, err := policy.HTTPClient(0, base).Get("http://8.8.8.8/resource")
	if err != nil {
		t.Fatalf("selected proxy should be reachable while target is checked independently: %v", err)
	}
	resp.Body.Close()

	// A direct request whose target happens to equal the configured proxy
	// address gets no proxy trust marker when the callback declines it (the
	// same decision made by ProxyFromEnvironment for NO_PROXY).
	direct := &http.Client{Transport: &http.Transport{Proxy: func(*http.Request) (*url.URL, error) { return nil, nil }}}
	_, err = policy.HTTPClient(0, direct).Get(proxy.URL + "/resource")
	if err == nil || !strings.Contains(err.Error(), "local or private") {
		t.Fatalf("direct private destination error = %v, want address rejection", err)
	}
}

func TestNetworkPolicyRechecksRedirectDestination(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://attacker.invalid/payload", http.StatusFound)
	}))
	defer server.Close()
	policy := URLPolicy{AllowPrivateNetworks: true, AllowedHosts: []string{"127.0.0.1"}}
	client := policy.HTTPClient(0, server.Client())
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, server.URL, nil)
	_, err := client.Do(req)
	if err == nil || !strings.Contains(err.Error(), "host is not allowed") {
		t.Fatalf("redirect error=%v, want host policy rejection", err)
	}
}

func TestNewHTTPAdapterUsesSecureDefaultPolicy(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer server.Close()
	adapter, err := NewHTTPAdapter(Modrinth, server.URL, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = adapter.Search(context.Background(), SearchRequest{})
	if err == nil {
		t.Fatal("production default policy reached a loopback server")
	}
}
