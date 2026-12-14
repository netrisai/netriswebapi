package http

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
)

func countingServer(t *testing.T, handler http.HandlerFunc) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var newConns atomic.Int32
	srv := httptest.NewUnstartedServer(handler)
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			newConns.Add(1)
		}
	}
	srv.Start()
	t.Cleanup(srv.Close)
	return srv, &newConns
}

func TestHTTPCredReusesConnectionsAcrossRequestsAndRedirects(t *testing.T) {
	var srvURL string
	srv, newConns := countingServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth":
			http.SetCookie(w, &http.Cookie{Name: "connect.sid", Value: "sid-1"})
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"isSuccess":true}`))
		case "/redirect-get":
			w.Header().Set("Location", srvURL+"/ok")
			w.WriteHeader(http.StatusMovedPermanently)
			_, _ = w.Write([]byte("moved permanently"))
		case "/redirect-post":
			w.Header().Set("Location", srvURL+"/ok")
			w.WriteHeader(http.StatusMovedPermanently)
			_, _ = w.Write([]byte("moved permanently"))
		case "/redirect-missing":
			w.WriteHeader(http.StatusMovedPermanently)
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[]}`))
		}
	})
	srvURL = srv.URL

	cred, err := NewHTTPCredentials(srv.URL, "u", "p", 5)
	if err != nil {
		t.Fatal(err)
	}
	if err := cred.LoginUser(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		if _, err := cred.GetRequest(srv.URL + "/ok"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := cred.Post(srv.URL+"/ok", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := cred.GetRequest(srv.URL + "/redirect-get"); err != nil {
		t.Fatal(err)
	}
	if _, err := cred.Post(srv.URL+"/redirect-post", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if got := newConns.Load(); got != 1 {
		t.Fatalf("expected 1 pooled TCP connection, got %d", got)
	}
	if _, err := cred.GetRequest(srv.URL + "/redirect-missing"); err == nil {
		t.Fatalf("expected error on 301 without Location header")
	}
}

func TestHTTPCredReusesIdlePoolBeyondDefaultPerHostLimit(t *testing.T) {
	const workers = 12
	release := make(chan struct{})
	var arrived atomic.Int32
	srv, newConns := countingServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("wave") == "1" {
			if arrived.Add(1) == workers {
				close(release)
			}
			<-release
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"isSuccess":true,"data":[]}`))
	})
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	// Also exercises lazy transport init on a struct literal without NewHTTPCredentials.
	cred := &HTTPCred{URL: *u, Timeout: 5}

	runWave := func(wave string) {
		var wg sync.WaitGroup
		wg.Add(workers)
		for i := 0; i < workers; i++ {
			go func() {
				defer wg.Done()
				if _, err := cred.GetRequest(srv.URL + "/ok?wave=" + wave); err != nil {
					t.Errorf("wave %s request failed: %v", wave, err)
				}
			}()
		}
		wg.Wait()
	}

	runWave("1")
	afterWave1 := newConns.Load()
	runWave("2")
	runWave("3")
	if got := newConns.Load(); got != afterWave1 {
		t.Fatalf("expected waves 2 and 3 to reuse wave 1 pool (%d conns), got %d", afterWave1, got)
	}
}

func TestHTTPCredRebuildsTransportOnInsecureToggleAndConcurrentLogin(t *testing.T) {
	srv, _ := countingServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "connect.sid", Value: "sid-2"})
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"isSuccess":true,"data":[]}`))
	})
	cred, err := NewHTTPCredentials(srv.URL, "u", "p", 5)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cred.GetRequest(srv.URL + "/ok"); err != nil {
		t.Fatal(err)
	}
	first := cred.transport
	cred.InsecureVerify(true)
	if _, err := cred.GetRequest(srv.URL + "/ok"); err != nil {
		t.Fatal(err)
	}
	if cred.transport == first || !cred.transport.TLSClientConfig.InsecureSkipVerify {
		t.Fatalf("expected new transport with InsecureSkipVerify=true")
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			switch i % 3 {
			case 0:
				_ = cred.LoginUser()
			case 1:
				cred.InsecureVerify(i%2 == 0)
			default:
				_, _ = cred.GetRequest(srv.URL + "/ok")
			}
		}(i)
	}
	wg.Wait()
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestHTTPCredHandlesNonTransportDefaultTransport(t *testing.T) {
	orig := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = orig })
	http.DefaultTransport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("custom DefaultTransport must not be called directly")
		return nil, nil
	})

	srv, _ := countingServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"isSuccess":true,"data":[]}`))
	})
	cred, err := NewHTTPCredentials(srv.URL, "u", "p", 5)
	if err != nil {
		t.Fatal(err)
	}
	reply, err := cred.GetRequest(srv.URL + "/ok")
	if err != nil {
		t.Fatalf("GetRequest failed with custom DefaultTransport: %v", err)
	}
	if reply.StatusCode != http.StatusOK {
		t.Fatalf("StatusCode = %d, want 200", reply.StatusCode)
	}
	if cred.transport == nil || cred.transport.MaxIdleConnsPerHost != maxIdleConnsPerHost {
		t.Fatalf("unexpected fallback transport: %+v", cred.transport)
	}
	if cred.transport.Proxy != nil {
		t.Fatalf("expected fallback transport Proxy to be nil")
	}
}

func TestHTTPCredTransportIgnoresProxyEnv(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("NO_PROXY", "")

	srv, _ := countingServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"isSuccess":true,"data":[]}`))
	})
	cred, err := NewHTTPCredentials(srv.URL, "u", "p", 5)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cred.GetRequest(srv.URL + "/ok"); err != nil {
		t.Fatalf("GetRequest failed with HTTP_PROXY set: %v", err)
	}
	if cred.transport == nil {
		t.Fatalf("expected initialized transport")
	}
	if cred.transport.Proxy != nil {
		t.Fatalf("expected transport Proxy to be nil to preserve direct routing")
	}
}
