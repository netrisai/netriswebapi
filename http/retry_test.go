package http

import (
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

const maintenancePage = `<!DOCTYPE html><html><body><h1>Netris controller is inaccessible due to maintenance.</h1></body></html>`

type response struct {
	status int
	body   string
	drop   bool
}

func retryServer(t *testing.T, responses ...response) (*HTTPCred, *int32) {
	t.Helper()
	calls := new(int32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int(atomic.AddInt32(calls, 1))
		if n > len(responses) {
			n = len(responses)
		}
		res := responses[n-1]
		if res.drop {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_ = conn.Close()
			return
		}
		w.WriteHeader(res.status)
		_, _ = w.Write([]byte(res.body))
	}))
	t.Cleanup(srv.Close)
	cred, err := NewHTTPCredentials(srv.URL, "u", "p", 5)
	if err != nil {
		t.Fatal(err)
	}
	cred.MaxRetries = 3
	cred.RetryMaxWait = time.Millisecond
	return cred, calls
}

func TestRetryByMethodAndResponse(t *testing.T) {
	ok := response{status: 200, body: `{"isSuccess":true}`}
	tests := map[string]struct {
		method    string
		responses []response
		calls     int32
		status    int
		wantErr   bool
	}{
		"get recovers from 503":                  {"GET", []response{{status: 503}, {status: 503}, ok}, 3, 200, false},
		"get recovers from 502 and 504":          {"GET", []response{{status: 502}, {status: 504}, ok}, 3, 200, false},
		"get recovers from a dropped connection": {"GET", []response{{drop: true}, ok}, 2, 200, false},
		"get recovers from a maintenance page":   {"GET", []response{{status: 200, body: maintenancePage}, ok}, 2, 200, false},
		"get gives up after max retries":         {"GET", []response{{status: 503}}, 4, 503, false},
		"get does not retry 500":                 {"GET", []response{{status: 500}}, 1, 500, false},
		"get does not retry 404":                 {"GET", []response{{status: 404}}, 1, 404, false},
		"get ignores the message in json":        {"GET", []response{{status: 200, body: `{"data":"inaccessible due to maintenance"}`}}, 1, 200, false},
		"delete recovers from 503":               {"DELETE", []response{{status: 503}, ok}, 2, 200, false},
		"retried delete accepts 404":             {"DELETE", []response{{status: 502}, {status: 404}}, 2, 200, false},
		"first delete keeps 404":                 {"DELETE", []response{{status: 404}}, 1, 404, false},
		"post recovers from a maintenance page":  {"POST", []response{{status: 503, body: maintenancePage}, ok}, 2, 200, false},
		"put recovers from a maintenance page":   {"PUT", []response{{status: 503, body: maintenancePage}, ok}, 2, 200, false},
		"post does not retry 502 maintenance":    {"POST", []response{{status: 502, body: maintenancePage}, ok}, 1, 502, false},
		"post does not retry 503":                {"POST", []response{{status: 503}, ok}, 1, 503, false},
		"put does not retry 504":                 {"PUT", []response{{status: 504}, ok}, 1, 504, false},
		"post does not retry a dropped request":  {"POST", []response{{drop: true}, ok}, 1, 0, true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			cred, calls := retryServer(t, tt.responses...)
			var reply HTTPReply
			var err error
			if tt.method == http.MethodGet {
				reply, err = cred.GetRequest(cred.URL.String())
			} else {
				reply, err = cred.CustomBodyRequest(tt.method, cred.URL.String(), []byte(`{}`))
			}
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, want error %v", err, tt.wantErr)
			}
			if reply.StatusCode != tt.status {
				t.Errorf("status = %d, want %d", reply.StatusCode, tt.status)
			}
			if got := atomic.LoadInt32(calls); got != tt.calls {
				t.Errorf("calls = %d, want %d", got, tt.calls)
			}
		})
	}
}

func TestRetryAfterTimeout(t *testing.T) {
	for name, stallBody := range map[string]bool{"headers": false, "body": true} {
		for _, method := range []string{http.MethodGet, http.MethodDelete} {
			t.Run(name+" "+method, func(t *testing.T) {
				calls := new(int32)
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if atomic.AddInt32(calls, 1) > 1 {
						return
					}
					if stallBody {
						w.Header().Set("Content-Length", "2")
						w.(http.Flusher).Flush()
					}
					time.Sleep(1200 * time.Millisecond)
				}))
				defer srv.Close()
				cred, err := NewHTTPCredentials(srv.URL, "u", "p", 1)
				if err != nil {
					t.Fatal(err)
				}
				cred.MaxRetries = 1
				cred.RetryMaxWait = time.Millisecond
				reply, err := cred.CustomBodyRequest(method, srv.URL, nil)
				if err != nil || reply.StatusCode != http.StatusOK {
					t.Fatalf("status = %d, err = %v", reply.StatusCode, err)
				}
				if got := atomic.LoadInt32(calls); got != 2 {
					t.Fatalf("calls = %d, want 2", got)
				}
			})
		}
	}
}

func TestRetriedDeleteReturnsSuccessBody(t *testing.T) {
	cred, _ := retryServer(t, response{status: 502}, response{status: 404, body: `{"isSuccess":false,"meta":{"statusCode":404}}`})
	reply, err := cred.Delete(cred.URL.String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := reply.Parse()
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsSuccess || result.Meta.StatusCode != http.StatusOK {
		t.Fatalf("unexpected body %s", reply.Data)
	}
}

func TestRetryIsOffByDefault(t *testing.T) {
	cred, calls := retryServer(t, response{status: 503})
	cred.MaxRetries = 0
	if _, err := cred.GetRequest(cred.URL.String()); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(calls); got != 1 {
		t.Fatalf("calls = %d, want 1", got)
	}
}

func TestPostRetriesRefusedConnection(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_ = listener.Close()

	cred, err := NewHTTPCredentials("http://"+address, "u", "p", 5)
	if err != nil {
		t.Fatal(err)
	}
	cred.MaxRetries = 1
	cred.RetryMaxWait = 200 * time.Millisecond

	started := make(chan *httptest.Server, 1)
	go func() {
		time.Sleep(50 * time.Millisecond)
		l, err := net.Listen("tcp", address)
		if err != nil {
			started <- nil
			return
		}
		srv := &httptest.Server{Listener: l, Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})}}
		srv.Start()
		started <- srv
	}()

	reply, err := cred.Post(cred.URL.String(), []byte(`{}`))
	srv := <-started
	if srv == nil {
		t.Skip("port was taken by another process")
	}
	defer srv.Close()
	if err != nil || reply.StatusCode != 200 {
		t.Fatalf("status = %d, err = %v", reply.StatusCode, err)
	}
}

func TestLoginRetries(t *testing.T) {
	cred, calls := retryServer(t, response{status: 503, body: maintenancePage}, response{status: 200})
	if err := cred.LoginUser(); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(calls); got != 2 {
		t.Fatalf("calls = %d, want 2", got)
	}
}

func TestLoginDoesNotRetryBadCredentials(t *testing.T) {
	cred, calls := retryServer(t, response{status: 401})
	if err := cred.LoginUser(); err == nil {
		t.Fatal("expected an error")
	}
	if got := atomic.LoadInt32(calls); got != 1 {
		t.Fatalf("calls = %d, want 1", got)
	}
}

func TestBulkAndLookupLeaveRetriesToTheCaller(t *testing.T) {
	cred, calls := retryServer(t, response{status: 503})
	if _, err := cred.Bulk(http.MethodDelete, cred.URL.String(), []int{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := cred.PostRead(cred.URL.String(), []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(calls); got != 2 {
		t.Fatalf("calls = %d, want 2", got)
	}
}

func TestRetryWaitIsCapped(t *testing.T) {
	cred := &HTTPCred{RetryMaxWait: 3 * time.Second}
	for retry, limit := range []time.Duration{time.Second, 2 * time.Second, 3 * time.Second, 3 * time.Second} {
		for i := 0; i < 50; i++ {
			if got := cred.retryWait(retry); got < limit/2 || got > limit {
				t.Fatalf("retryWait(%d) = %s, want between %s and %s", retry, got, limit/2, limit)
			}
		}
	}
}
