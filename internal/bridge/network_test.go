package bridge

import (
	"bufio"
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestProxyAddressParsingAndEnvironmentPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name, value, fallback, expected string
	}{
		{"host-port", "127.0.0.1:7890", "http", "http://127.0.0.1:7890"},
		{"http-prefix", "http://proxy.example:8080", "http", "http://proxy.example:8080"},
		{"https-prefix", "https://proxy.example:443", "http", "https://proxy.example:443"},
		{"socks-prefix", "socks5://u:p@proxy.example:1080", "http", "socks5://u:p@proxy.example:1080"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proxy, err := parseProxyURL(tc.value, tc.fallback)
			if err != nil || proxy.String() != tc.expected {
				t.Fatalf("proxy %q: %v, %v", tc.value, proxy, err)
			}
		})
	}
	for _, value := range []string{"http://", "file://proxy.example", "://invalid"} {
		if proxy, err := parseProxyURL(value, "http"); err == nil || proxy != nil {
			t.Fatalf("accepted invalid proxy %q: %v", value, proxy)
		}
	}
	for _, key := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
		t.Setenv(key, "")
	}
	t.Setenv("HTTPS_PROXY", "socks5h://127.0.0.1:1080")
	proxy, err := configuredProxy("example.com:443")
	if err != nil || proxy.String() != "socks5h://127.0.0.1:1080" {
		t.Fatal(proxy, err)
	}
	if directTLSTimeout < 5*time.Second {
		t.Fatal("direct TLS budget regressed below the weak-network baseline")
	}
	for _, tc := range []struct {
		value, expected string
	}{
		{"proxy.example:8080", "http://proxy.example:8080"},
		{"http://proxy.example:8080", "http://proxy.example:8080"},
		{"https://proxy.example:443", "https://proxy.example:443"},
		{"http=plain.example:80;https=secure.example:443", "http://secure.example:443"},
		{"SOCKS=socks.example:1080", "socks5://socks.example:1080"},
		{"proxy-one.example:80; proxy-two.example:81", "http://proxy-one.example:80"},
	} {
		proxy, err := parseWindowsProxyServer(tc.value)
		if err != nil || proxy == nil || proxy.String() != tc.expected {
			t.Fatalf("Windows proxy %q: %#v, %v", tc.value, proxy, err)
		}
	}
	if proxy, err := parseWindowsProxyServer("http=;https="); err != nil || proxy != nil {
		t.Fatal(proxy, err)
	}
}

func TestWindowsProxyBypassMatchesActualTarget(t *testing.T) {
	for _, tc := range []struct {
		name, address, bypass string
		want                  bool
	}{
		{"exact-host", "github.com:443", "github.com", true},
		{"exact-host-port", "github.com:443", "github.com:443", true},
		{"port-mismatch", "github.com:443", "github.com:8443", false},
		{"case-and-trailing-dot", "GitHub.COM.:443", "github.com", true},
		{"subdomain-wildcard", "api.github.com:443", "*.github.com", true},
		{"root-is-not-subdomain", "github.com:443", "*.github.com", false},
		{"middle-wildcard", "api.edge.example.com:443", "api.*.example.com", true},
		{"leading-dot", "api.example.com:443", ".example.com", true},
		{"url-entry", "github.com:443", "https://github.com", true},
		{"local-name", "intranet:443", "<local>", true},
		{"local-does-not-match-domain", "intranet.example:443", "<local>", false},
		{"local-does-not-match-ip", "127.0.0.1:443", "<local>", false},
		{"ipv6", "[::1]:443", "[::1]", true},
		{"list", "github.com:443", "localhost; *.example.com, github.com", true},
		{"unmatched", "github.com:443", "localhost;*.example.com", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := windowsProxyBypasses(tc.address, tc.bypass); got != tc.want {
				t.Fatalf("bypass %q for %q: got %t want %t", tc.bypass, tc.address, got, tc.want)
			}
		})
	}
}

func TestTLSNeverTrustsAnUnverifiedCertificate(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("untrusted TLS request reached the server") }))
	defer server.Close()
	conn, err := tunnelTLS(context.Background(), server.Listener.Addr().String(), nil, time.Second)
	if conn != nil {
		conn.Close()
		t.Fatal("untrusted certificate accepted")
	}
	var certificate *net.OpError
	var authority x509.UnknownAuthorityError
	if err == nil || !(errors.As(err, &authority) || errors.As(err, &certificate)) {
		t.Fatal("missing TLS verification error", err)
	}
}
func TestHTTPProxyUsesCONNECTWithoutRelaxingTLS(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	target := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("untrusted TLS request reached target") }))
	defer target.Close()
	done := make(chan error, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			done <- err
			return
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(3 * time.Second))
		reader := bufio.NewReader(c)
		request, err := http.ReadRequest(reader)
		if err != nil {
			done <- err
			return
		}
		if request.Method != "CONNECT" || request.Host != target.Listener.Addr().String() {
			done <- errors.New("invalid CONNECT")
			return
		}
		upstream, err := net.DialTimeout("tcp", request.Host, time.Second)
		if err != nil {
			done <- err
			return
		}
		defer upstream.Close()
		_, err = io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n")
		if err != nil {
			done <- err
			return
		}
		go io.Copy(upstream, reader)
		_, err = io.Copy(c, upstream)
		done <- err
	}()
	proxy, _ := url.Parse("http://" + l.Addr().String())
	conn, err := tunnelTLS(context.Background(), target.Listener.Addr().String(), proxy, time.Second)
	if conn != nil {
		conn.Close()
		t.Fatal("CONNECT bypassed certificate verification")
	}
	var authority x509.UnknownAuthorityError
	if !errors.As(err, &authority) {
		t.Fatal("unexpected TLS failure", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
func TestSOCKS5AuthenticationAndTarget(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	done := make(chan error, 1)
	go func() {
		defer server.Close()
		_ = server.SetDeadline(time.Now().Add(time.Second))
		greeting := make([]byte, 4)
		if _, err := io.ReadFull(server, greeting); err != nil {
			done <- err
			return
		}
		if string(greeting) != string([]byte{5, 2, 0, 2}) {
			done <- errors.New("invalid greeting")
			return
		}
		_, _ = server.Write([]byte{5, 2})
		auth := make([]byte, 5)
		if _, err := io.ReadFull(server, auth); err != nil {
			done <- err
			return
		}
		if string(auth) != string([]byte{1, 1, 'u', 1, 'p'}) {
			done <- errors.New("invalid credentials")
			return
		}
		_, _ = server.Write([]byte{1, 0})
		header := make([]byte, 5)
		if _, err := io.ReadFull(server, header); err != nil {
			done <- err
			return
		}
		address := make([]byte, int(header[4])+2)
		if _, err := io.ReadFull(server, address); err != nil {
			done <- err
			return
		}
		if header[3] != 3 || string(address[:len(address)-2]) != "example.invalid" || address[len(address)-2] != 1 || address[len(address)-1] != 187 {
			done <- errors.New("incorrect target")
			return
		}
		_, err := server.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
		done <- err
	}()
	proxy, _ := url.Parse("socks5://u:p@127.0.0.1:1080")
	if err := socksConnect(client, "example.invalid:443", proxy); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestUpstreamDoesNotFollowRedirectOrReplayBody(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		http.Redirect(w, r, "/unexpected", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	a := testApp(t, nil)
	a.client = server.Client()
	r, err := a.request(context.Background(), "POST", server.URL, []byte(`{"private":"conversation"}`), headers("synthetic-token"))
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if calls != 1 || r.StatusCode != http.StatusTemporaryRedirect {
		t.Fatal("upstream request silently redirected", calls, r.StatusCode)
	}
}
