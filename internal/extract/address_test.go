package extract

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestIsPublic(t *testing.T) {
	for addr, want := range map[string]bool{
		"1.1.1.1": true, "100.63.255.255": true, "100.128.0.1": true, "2606:4700::1111": true,
		"127.0.0.1": false, "10.1.2.3": false, "172.16.0.1": false, "192.168.1.1": false,
		"100.105.247.54": false, "169.254.169.254": false, "0.0.0.0": false, "224.0.0.1": false, "255.255.255.255": false,
		"::1": false, "::": false, "fe80::1": false, "fd7a:115c:a1e0::1": false, "::ffff:127.0.0.1": false,
		"198.18.0.1": false, "2001::1": false, "2001:4860:4860::8888": true,
		"64:ff9b::7f00:1": false, "2002:7f00:1::": false, "::7f00:1": false,
	} {
		if got := isPublic(netip.MustParseAddr(addr)); got != want {
			t.Errorf("isPublic(%s) = %v", addr, got)
		}
	}
}

func TestRefusesPrivateAddresses(t *testing.T) {
	var hits, solverHits atomic.Int32
	private := serve(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write([]byte(smallRecipe))
	})
	solver := serve(t, func(w http.ResponseWriter, r *http.Request) { solverHits.Add(1) })
	port := private[strings.LastIndex(private, ":"):]

	p := NewPipeline()
	p.flareSolverURL = solver
	for _, url := range []string{private, "http://localhost" + port, "http://[::ffff:127.0.0.1]" + port, "http://2130706433" + port, "http://0" + port} {
		if res := p.Extract(t.Context(), url); res.Error == nil {
			t.Errorf("%s was read: %+v", url, res.Recipe)
		}
	}
	if res := p.Extract(t.Context(), private); !errors.Is(res.Error, errPrivateAddress) {
		t.Errorf("got %v", res.Error)
	}
	if hits.Load() != 0 || solverHits.Load() != 0 {
		t.Errorf("reached the private server %d times and flaresolverr %d times", hits.Load(), solverHits.Load())
	}
}

func TestRefusesRedirectToPrivateAddress(t *testing.T) {
	private := serve(t, func(w http.ResponseWriter, r *http.Request) { t.Error("followed the redirect") })
	client := publicClient(time.Second)
	guarded := client.Transport
	client.Transport = roundTripper(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "public.example" {
			return guarded.RoundTrip(r)
		}
		return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {private}}, Body: http.NoBody, Request: r}, nil
	})
	solver := serve(t, func(w http.ResponseWriter, r *http.Request) { t.Error("asked flaresolverr to follow it instead") })
	p := &Pipeline{client: client, flareSolverURL: solver, checkHost: anyHost}
	if res := p.Extract(t.Context(), "http://public.example/"); !errors.Is(res.Error, errPrivateAddress) {
		t.Errorf("got %+v", res)
	}
}

func TestConnectsWithoutAProxy(t *testing.T) {
	if publicClient(time.Second).Transport.(*http.Transport).Proxy != nil {
		t.Error("a proxy would connect for pear, so private addresses would not be refused")
	}
}

func TestCheckPublicHost(t *testing.T) {
	for _, url := range []string{"", "about:blank", "file:///etc/passwd", "ftp://1.1.1.1/", "http://127.0.0.1/", "http://[::1]/", "http://"} {
		if checkPublicHost(t.Context(), url) == nil {
			t.Errorf("%q was allowed", url)
		}
	}
	if err := checkPublicHost(t.Context(), "http://1.1.1.1/"); err != nil {
		t.Errorf("public address: %v", err)
	}
}

// FlareSolverr follows redirects by itself, so where it ended up is checked afterwards.
func TestRefusesPrivatePageFromFlareSolver(t *testing.T) {
	blocked := serve(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) })
	solver := serve(t, func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"status":   "ok",
			"solution": map[string]any{"url": "http://127.0.0.1/admin", "response": smallRecipe},
		})
	})
	p := &Pipeline{client: http.DefaultClient, flareSolverURL: solver, checkHost: func(_ context.Context, url string) error {
		if url == blocked {
			return nil
		}
		return checkPublicHost(t.Context(), url)
	}}
	if res := p.Extract(t.Context(), blocked); !errors.Is(res.Error, errPrivateAddress) {
		t.Errorf("got %+v", res)
	}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
