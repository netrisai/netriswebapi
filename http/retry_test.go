/*
Copyright 2026. Netris, Inc.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package http

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

const testMaintenanceHTML = `<!DOCTYPE html><html><body><h1>Netris controller is inaccessible due to maintenance.</h1></body></html>`

func newTestCred(t *testing.T, url string, maxRetries int) *HTTPCred {
	t.Helper()
	cred, err := NewHTTPCredentials(url, "user", "pass", 2)
	if err != nil {
		t.Fatalf("NewHTTPCredentials: %v", err)
	}
	cred.RetryMinWait = time.Millisecond
	cred.SetRetry(maxRetries, 5*time.Millisecond)
	return cred
}

func TestGetRetries503AndSucceeds(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&attempts, 1)
		if n <= 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("service unavailable"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"isSuccess":true,"data":{"ok":true}}`))
	}))
	defer srv.Close()

	cred := newTestCred(t, srv.URL, 3)
	res, err := cred.Get(srv.URL + "/api/v2/sites")
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	if !res.IsSuccess {
		t.Fatalf("expected IsSuccess=true, got %+v", res)
	}
	if got := atomic.LoadInt32(&attempts); got != 3 {
		t.Fatalf("attempts = %d, want 3", got)
	}
}

func TestGetRetries502And504AndConnectionReset(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch atomic.AddInt32(&attempts, 1) {
		case 1:
			w.WriteHeader(http.StatusBadGateway)
		case 2:
			w.WriteHeader(http.StatusGatewayTimeout)
		case 3:
			hj, ok := w.(http.Hijacker)
			if !ok {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			conn, _, err := hj.Hijack()
			if err == nil {
				_ = conn.Close()
			}
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[]}`))
		}
	}))
	defer srv.Close()

	cred := newTestCred(t, srv.URL, 3)
	reply, err := cred.GetRequest(srv.URL + "/api/v2/sites")
	if err != nil {
		t.Fatalf("GetRequest failed: %v", err)
	}
	if reply.StatusCode != http.StatusOK {
		t.Fatalf("StatusCode = %d, want 200", reply.StatusCode)
	}
	if got := atomic.LoadInt32(&attempts); got != 4 {
		t.Fatalf("attempts = %d, want 4", got)
	}
}

func TestDeleteRetriesAndTreats404OnRetryAsSuccess(t *testing.T) {
	t.Run("404 after transient failure counts as success", func(t *testing.T) {
		var attempts int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if atomic.AddInt32(&attempts, 1) == 1 {
				w.WriteHeader(http.StatusGatewayTimeout)
				return
			}
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"isSuccess":false,"message":"Not found"}`))
		}))
		defer srv.Close()

		cred := newTestCred(t, srv.URL, 3)
		reply, err := cred.Delete(srv.URL+"/api/v2/vnet/42", nil)
		if err != nil {
			t.Fatalf("Delete failed: %v", err)
		}
		if reply.StatusCode != http.StatusOK {
			t.Fatalf("StatusCode = %d, want 200", reply.StatusCode)
		}
		parsed, err := reply.Parse()
		if err != nil || !parsed.IsSuccess {
			t.Fatalf("reply.Parse() = (%+v, %v), want IsSuccess=true", parsed, err)
		}
		if got := atomic.LoadInt32(&attempts); got != 2 {
			t.Fatalf("attempts = %d, want 2", got)
		}
	})

	t.Run("404 on first attempt is not rewritten", func(t *testing.T) {
		var attempts int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&attempts, 1)
			w.WriteHeader(http.StatusNotFound)
		}))
		defer srv.Close()

		cred := newTestCred(t, srv.URL, 3)
		reply, err := cred.Delete(srv.URL+"/api/v2/vnet/99", nil)
		if err != nil {
			t.Fatalf("Delete failed: %v", err)
		}
		if reply.StatusCode != http.StatusNotFound {
			t.Fatalf("StatusCode = %d, want 404", reply.StatusCode)
		}
		if got := atomic.LoadInt32(&attempts); got != 1 {
			t.Fatalf("attempts = %d, want 1", got)
		}
	})
}

func TestPostAndPutNotRetriedOnBackend5xx(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodPut} {
		for _, code := range []int{http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout} {
			name := fmt.Sprintf("%s/%d", method, code)
			t.Run(name, func(t *testing.T) {
				var attempts int32
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					atomic.AddInt32(&attempts, 1)
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(code)
					_, _ = w.Write([]byte(`{"isSuccess":false,"message":"backend error"}`))
				}))
				defer srv.Close()

				cred := newTestCred(t, srv.URL, 3)
				var reply HTTPReply
				var err error
				if method == http.MethodPost {
					reply, err = cred.Post(srv.URL+"/api/v2/vpc", []byte(`{"name":"test"}`))
				} else {
					reply, err = cred.Put(srv.URL+"/api/v2/vpc/1", []byte(`{"name":"test"}`))
				}
				if err != nil {
					t.Fatalf("%s returned error: %v", method, err)
				}
				if reply.StatusCode != code {
					t.Fatalf("StatusCode = %d, want %d", reply.StatusCode, code)
				}
				if got := atomic.LoadInt32(&attempts); got != 1 {
					t.Fatalf("attempts = %d, want 1 (must not retry %s after backend %d)", got, method, code)
				}
			})
		}
	}
}

func TestPostAndPutRetriedOnMaintenanceResponse(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodPut} {
		for _, contentType := range []string{"text/html", "text/html; charset=utf-8"} {
			t.Run(method+"_"+contentType, func(t *testing.T) {
				var attempts int32
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if atomic.AddInt32(&attempts, 1) <= 2 {
						w.Header().Set("Content-Type", contentType)
						w.WriteHeader(http.StatusServiceUnavailable)
						_, _ = w.Write([]byte(testMaintenanceHTML))
						return
					}
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte(`{"isSuccess":true,"data":{"id":7}}`))
				}))
				defer srv.Close()

				cred := newTestCred(t, srv.URL, 3)
				var reply HTTPReply
				var err error
				if method == http.MethodPost {
					reply, err = cred.Post(srv.URL+"/api/v2/vpc", []byte(`{"name":"test"}`))
				} else {
					reply, err = cred.Put(srv.URL+"/api/v2/vpc/7", []byte(`{"name":"test"}`))
				}
				if err != nil {
					t.Fatalf("%s failed: %v", method, err)
				}
				if reply.StatusCode != http.StatusOK {
					t.Fatalf("StatusCode = %d, want 200", reply.StatusCode)
				}
				if got := atomic.LoadInt32(&attempts); got != 3 {
					t.Fatalf("attempts = %d, want 3", got)
				}
			})
		}
	}
}

func TestPostAndPutNotRetriedOn503NonHTMLMaintenanceMarker(t *testing.T) {
	jsonMaintenance := `{"isSuccess":false,"message":"Netris controller is inaccessible due to maintenance"}`
	cases := []struct {
		name        string
		contentType string
		body        string
	}{
		{name: "application_json", contentType: "application/json", body: jsonMaintenance},
		{name: "application_json_charset", contentType: "application/json; charset=utf-8", body: jsonMaintenance},
		{name: "problem_json", contentType: "application/problem+json", body: jsonMaintenance},
		{name: "text_plain", contentType: "text/plain", body: testMaintenanceHTML},
		{name: "html_type_with_json_body", contentType: "text/html", body: jsonMaintenance},
	}

	for _, method := range []string{http.MethodPost, http.MethodPut} {
		for _, tc := range cases {
			t.Run(method+"_"+tc.name, func(t *testing.T) {
				var attempts int32
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					atomic.AddInt32(&attempts, 1)
					w.Header().Set("Content-Type", tc.contentType)
					w.WriteHeader(http.StatusServiceUnavailable)
					_, _ = w.Write([]byte(tc.body))
				}))
				defer srv.Close()

				cred := newTestCred(t, srv.URL, 3)
				var reply HTTPReply
				var err error
				if method == http.MethodPost {
					reply, err = cred.Post(srv.URL+"/api/v2/vpc", []byte(`{"name":"test"}`))
				} else {
					reply, err = cred.Put(srv.URL+"/api/v2/vpc/7", []byte(`{"name":"test"}`))
				}
				if err != nil {
					t.Fatalf("%s error: %v", method, err)
				}
				if reply.StatusCode != http.StatusServiceUnavailable {
					t.Fatalf("StatusCode = %d, want 503", reply.StatusCode)
				}
				if got := atomic.LoadInt32(&attempts); got != 1 {
					t.Fatalf("attempts = %d, want 1 (must not retry %s on 503 %s)", got, method, tc.contentType)
				}
			})
		}
	}
}

func TestPostAndPutNotRetriedOnDroppedResponseAfterWrite(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodPut} {
		t.Run(method, func(t *testing.T) {
			var attempts int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				atomic.AddInt32(&attempts, 1)
				hj, ok := w.(http.Hijacker)
				if !ok {
					t.Error("ResponseWriter does not implement http.Hijacker")
					return
				}
				conn, _, err := hj.Hijack()
				if err == nil {
					_ = conn.Close()
				}
			}))
			defer srv.Close()

			cred := newTestCred(t, srv.URL, 3)
			var err error
			if method == http.MethodPost {
				_, err = cred.Post(srv.URL+"/api/v2/vpc", []byte(`{"name":"test"}`))
			} else {
				_, err = cred.Put(srv.URL+"/api/v2/vpc/7", []byte(`{"name":"test"}`))
			}
			if err == nil {
				t.Fatalf("%s: expected error on dropped connection", method)
			}
			if got := atomic.LoadInt32(&attempts); got != 1 {
				t.Fatalf("attempts = %d, want 1 (must not retry %s after response lost)", got, method)
			}
		})
	}
}

func TestPostAndPutNotRetriedOn504Or500MaintenanceResponse(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodPut} {
		for _, code := range []int{http.StatusInternalServerError, http.StatusGatewayTimeout} {
			t.Run(fmt.Sprintf("%s_%d_maintenance", method, code), func(t *testing.T) {
				var attempts int32
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					atomic.AddInt32(&attempts, 1)
					w.Header().Set("Content-Type", "text/html")
					w.WriteHeader(code)
					_, _ = w.Write([]byte(testMaintenanceHTML))
				}))
				defer srv.Close()

				cred := newTestCred(t, srv.URL, 3)
				var reply HTTPReply
				var err error
				if method == http.MethodPost {
					reply, err = cred.Post(srv.URL+"/api/v2/vpc", []byte(`{"name":"test"}`))
				} else {
					reply, err = cred.Put(srv.URL+"/api/v2/vpc/1", []byte(`{"name":"test"}`))
				}
				if err != nil {
					t.Fatalf("%s error: %v", method, err)
				}
				if reply.StatusCode != code {
					t.Fatalf("StatusCode = %d, want %d", reply.StatusCode, code)
				}
				if got := atomic.LoadInt32(&attempts); got != 1 {
					t.Fatalf("attempts = %d, want 1 (must not retry %s on %d maintenance page)", got, method, code)
				}
			})
		}
	}
}

func TestLoginUserRetryAndNoRetryOnAuthFailure(t *testing.T) {
	t.Run("does not retry 401 or 403", func(t *testing.T) {
		for _, code := range []int{http.StatusUnauthorized, http.StatusForbidden} {
			var attempts int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				atomic.AddInt32(&attempts, 1)
				w.WriteHeader(code)
				_, _ = w.Write([]byte(`{"isSuccess":false,"message":"invalid credentials"}`))
			}))
			cred := newTestCred(t, srv.URL, 3)
			err := cred.LoginUser()
			srv.Close()
			if err == nil {
				t.Fatalf("status %d: expected auth error, got nil", code)
			}
			if got := atomic.LoadInt32(&attempts); got != 1 {
				t.Fatalf("status %d: attempts = %d, want 1", code, got)
			}
		}
	})

	t.Run("retries 503 and succeeds", func(t *testing.T) {
		var attempts int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if atomic.AddInt32(&attempts, 1) <= 2 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "connect.sid", Value: "sid-ok"})
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"isSuccess":true}`))
		}))
		defer srv.Close()

		cred := newTestCred(t, srv.URL, 3)
		if err := cred.LoginUser(); err != nil {
			t.Fatalf("LoginUser failed: %v", err)
		}
		if got := atomic.LoadInt32(&attempts); got != 3 {
			t.Fatalf("attempts = %d, want 3", got)
		}
	})
}

func TestPostRetriedOnConnectionRefused(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	addr := "http://" + ln.Addr().String()
	_ = ln.Close()

	cred := newTestCred(t, addr, 2)
	cred.RetryMinWait = 15 * time.Millisecond
	cred.RetryMaxWait = 30 * time.Millisecond

	start := time.Now()
	_, err = cred.Post(addr+"/api/v2/vpc", []byte(`{"name":"test"}`))
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected connection refused error")
	}
	if !isConnectionRefused(err) {
		t.Fatalf("expected connection refused error, got: %v", err)
	}
	// 2 retries with minWait=15ms (jitter >= 7.5ms + 15ms = 22.5ms) proves retries ran.
	if elapsed < 18*time.Millisecond {
		t.Fatalf("elapsed %v too short; expected connection-refused retries to run", elapsed)
	}
}

func TestRetryDisabledWhenMaxRetriesZero(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	cred := newTestCred(t, srv.URL, 0)
	reply, err := cred.GetRequest(srv.URL + "/api/v2/sites")
	if err != nil {
		t.Fatalf("GetRequest error: %v", err)
	}
	if reply.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("StatusCode = %d, want 503", reply.StatusCode)
	}
	if got := atomic.LoadInt32(&attempts); got != 1 {
		t.Fatalf("attempts = %d, want 1", got)
	}
}

func TestPostAndPutNotRetriedOn502MaintenanceResponse(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodPut} {
		t.Run(method, func(t *testing.T) {
			var attempts int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				atomic.AddInt32(&attempts, 1)
				w.Header().Set("Content-Type", "text/html")
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte(testMaintenanceHTML))
			}))
			defer srv.Close()

			cred := newTestCred(t, srv.URL, 3)
			reply, err := cred.CustomBodyRequest(method, srv.URL+"/api/v2/vpc", []byte(`{"name":"test"}`))
			if err != nil {
				t.Fatalf("%s error: %v", method, err)
			}
			if reply.StatusCode != http.StatusBadGateway {
				t.Fatalf("StatusCode = %d, want 502", reply.StatusCode)
			}
			if got := atomic.LoadInt32(&attempts); got != 1 {
				t.Fatalf("attempts = %d, want 1 (must not retry %s on 502 maintenance page)", got, method)
			}
		})
	}
}

func TestDelete404SynthesisRequiresAmbiguousAttempt(t *testing.T) {
	t.Run("ECONNREFUSED then 404 returns real 404", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("net.Listen: %v", err)
		}
		tcpAddr := ln.Addr().String()
		_ = ln.Close()

		var attempts int32
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&attempts, 1)
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"isSuccess":false,"message":"Not found"}`))
		}))

		startDone := make(chan error, 1)
		go func() {
			time.Sleep(20 * time.Millisecond)
			rebound, listenErr := net.Listen("tcp", tcpAddr)
			if listenErr != nil {
				startDone <- listenErr
				return
			}
			srv.Listener = rebound
			srv.Start()
			startDone <- nil
		}()

		baseURL := "http://" + tcpAddr
		cred := newTestCred(t, baseURL, 3)
		cred.RetryMinWait = 100 * time.Millisecond
		cred.RetryMaxWait = 100 * time.Millisecond

		start := time.Now()
		reply, reqErr := cred.Delete(baseURL+"/api/v2/vnet/42", nil)
		elapsed := time.Since(start)

		if listenErr := <-startDone; listenErr != nil {
			t.Fatalf("re-listen %s: %v", tcpAddr, listenErr)
		}
		defer srv.Close()

		if reqErr != nil {
			t.Fatalf("Delete failed: %v", reqErr)
		}
		if elapsed < 45*time.Millisecond {
			t.Fatalf("elapsed %v too short; expected initial ECONNREFUSED retry", elapsed)
		}
		if reply.StatusCode != http.StatusNotFound {
			t.Fatalf("StatusCode = %d, want 404", reply.StatusCode)
		}
		if got := atomic.LoadInt32(&attempts); got != 1 {
			t.Fatalf("attempts = %d, want 1", got)
		}
	})

	t.Run("503 maintenance then 404 returns real 404", func(t *testing.T) {
		var attempts int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if atomic.AddInt32(&attempts, 1) == 1 {
				w.Header().Set("Content-Type", "text/html")
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(testMaintenanceHTML))
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}))
		defer srv.Close()

		cred := newTestCred(t, srv.URL, 3)
		reply, err := cred.Delete(srv.URL+"/api/v2/vnet/42", nil)
		if err != nil {
			t.Fatalf("Delete failed: %v", err)
		}
		if reply.StatusCode != http.StatusNotFound {
			t.Fatalf("StatusCode = %d, want 404", reply.StatusCode)
		}
		if got := atomic.LoadInt32(&attempts); got != 2 {
			t.Fatalf("attempts = %d, want 2", got)
		}
	})

	t.Run("503 JSON maintenance marker then 404 yields synthetic 200", func(t *testing.T) {
		var attempts int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if atomic.AddInt32(&attempts, 1) == 1 {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"isSuccess":false,"message":"Netris controller is inaccessible due to maintenance"}`))
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}))
		defer srv.Close()

		cred := newTestCred(t, srv.URL, 3)
		reply, err := cred.Delete(srv.URL+"/api/v2/vnet/42", nil)
		if err != nil {
			t.Fatalf("Delete failed: %v", err)
		}
		if reply.StatusCode != http.StatusOK {
			t.Fatalf("StatusCode = %d, want 200", reply.StatusCode)
		}
		parsed, err := reply.Parse()
		if err != nil || !parsed.IsSuccess {
			t.Fatalf("reply.Parse() = (%+v, %v), want IsSuccess=true", parsed, err)
		}
		if got := atomic.LoadInt32(&attempts); got != 2 {
			t.Fatalf("attempts = %d, want 2", got)
		}
	})

	t.Run("502 maintenance then 404 yields synthetic 200", func(t *testing.T) {
		var attempts int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if atomic.AddInt32(&attempts, 1) == 1 {
				w.Header().Set("Content-Type", "text/html")
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte(testMaintenanceHTML))
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}))
		defer srv.Close()

		cred := newTestCred(t, srv.URL, 3)
		reply, err := cred.Delete(srv.URL+"/api/v2/vnet/42", nil)
		if err != nil {
			t.Fatalf("Delete failed: %v", err)
		}
		if reply.StatusCode != http.StatusOK {
			t.Fatalf("StatusCode = %d, want 200", reply.StatusCode)
		}
		parsed, err := reply.Parse()
		if err != nil || !parsed.IsSuccess {
			t.Fatalf("reply.Parse() = (%+v, %v), want IsSuccess=true", parsed, err)
		}
		if got := atomic.LoadInt32(&attempts); got != 2 {
			t.Fatalf("attempts = %d, want 2", got)
		}
	})

	t.Run("timeout then 404 yields synthetic 200", func(t *testing.T) {
		var attempts int32
		release := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if atomic.AddInt32(&attempts, 1) == 1 {
				<-release
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}))
		defer func() {
			close(release)
			srv.Close()
		}()

		cred := newTestCred(t, srv.URL, 3)
		cred.Timeout = 1
		reply, err := cred.Delete(srv.URL+"/api/v2/vnet/42", nil)
		if err != nil {
			t.Fatalf("Delete failed: %v", err)
		}
		if reply.StatusCode != http.StatusOK {
			t.Fatalf("StatusCode = %d, want 200", reply.StatusCode)
		}
		parsed, err := reply.Parse()
		if err != nil || !parsed.IsSuccess {
			t.Fatalf("reply.Parse() = (%+v, %v), want IsSuccess=true", parsed, err)
		}
		if got := atomic.LoadInt32(&attempts); got != 2 {
			t.Fatalf("attempts = %d, want 2", got)
		}
	})
}

func TestInvalidRedirectNotRetried(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			var attempts int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				atomic.AddInt32(&attempts, 1)
				w.WriteHeader(http.StatusMovedPermanently)
			}))
			defer srv.Close()

			cred := newTestCred(t, srv.URL, 3)
			var err error
			if method == http.MethodGet {
				_, err = cred.GetRequest(srv.URL + "/api/v2/sites")
			} else {
				_, err = cred.Delete(srv.URL+"/api/v2/vnet/42", nil)
			}
			if err == nil {
				t.Fatalf("%s: expected error for 301 without Location", method)
			}
			if !errors.Is(err, errRequestBuild) {
				t.Fatalf("%s: error %v does not wrap errRequestBuild", method, err)
			}
			if got := atomic.LoadInt32(&attempts); got != 1 {
				t.Fatalf("%s: attempts = %d, want 1", method, got)
			}
		})
	}
}

func TestRetryDelayBounds(t *testing.T) {
	minWait := 10 * time.Millisecond
	maxWait := 25 * time.Millisecond
	for attempt := 0; attempt < 6; attempt++ {
		d := retryDelay(attempt, minWait, maxWait)
		if d > maxWait {
			t.Fatalf("attempt %d: delay %v exceeds maxWait %v", attempt, d, maxWait)
		}
		if d <= 0 {
			t.Fatalf("attempt %d: delay %v must be positive", attempt, d)
		}
	}
}

func TestSequentialRequestsCloseIdleConnections(t *testing.T) {
	var opened, closed int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"isSuccess":true,"data":[]}`))
	}))
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			atomic.AddInt32(&opened, 1)
		case http.StateClosed:
			atomic.AddInt32(&closed, 1)
		}
	}
	srv.Start()
	defer srv.Close()

	cred := newTestCred(t, srv.URL, 0)
	if err := cred.LoginUser(); err != nil {
		t.Fatalf("LoginUser: %v", err)
	}
	for i := 0; i < 10; i++ {
		if _, err := cred.GetRequest(srv.URL + "/api/v2/sites"); err != nil {
			t.Fatalf("GetRequest #%d: %v", i, err)
		}
		if _, err := cred.Post(srv.URL+"/api/v2/sites", []byte(`{}`)); err != nil {
			t.Fatalf("Post #%d: %v", i, err)
		}
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if atomic.LoadInt32(&closed) == atomic.LoadInt32(&opened) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	gotOpened := atomic.LoadInt32(&opened)
	gotClosed := atomic.LoadInt32(&closed)
	if gotOpened == 0 {
		t.Fatalf("expected opened connections > 0")
	}
	if gotClosed != gotOpened {
		t.Fatalf("leaked idle connections: opened=%d closed=%d", gotOpened, gotClosed)
	}
}
