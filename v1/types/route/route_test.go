package route

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	nhttp "github.com/netrisai/netriswebapi/http"
)

func newTestClient(t *testing.T, handler http.HandlerFunc) *RouteClient {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	cred, err := nhttp.NewHTTPCredentials(srv.URL, "u", "p", 5)
	if err != nil {
		t.Fatal(err)
	}
	return New(cred)
}

func TestGetByIDQueriesSingleRouteWithoutSites(t *testing.T) {
	var gotPath, gotQuery string
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		if r.URL.Path == "/api/sites" {
			t.Errorf("unexpected GET /api/sites call")
		}
		_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":42,"prefix":"10.10.0.0","prefix_length":24,"next_hop":"10.0.0.1","site_id":2,"state":"enabled","vpc":{"id":101,"name":"v101"}}]}`))
	})

	got, err := client.GetByID(42, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.ID != 42 || gotPath != "/api/routes" || gotQuery != "id=42" {
		t.Fatalf("unexpected default-vpc lookup: path=%q query=%q route=%+v", gotPath, gotQuery, got)
	}

	got, err = client.GetByID(42, 101)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.Vpc.ID != 101 || gotQuery != "id=42&filterByVpc=101" {
		t.Fatalf("unexpected vpc lookup: query=%q route=%+v", gotQuery, got)
	}
}

func TestGetByIDNotFoundFiltersAndInvalidID(t *testing.T) {
	var calls atomic.Int32
	var body string
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(body))
	})

	for _, invalidID := range []int{0, -1} {
		if got, err := client.GetByID(invalidID, 0); err == nil || got != nil || calls.Load() != 0 {
			t.Fatalf("expected error without request for id=%d, got route=%+v err=%v calls=%d", invalidID, got, err, calls.Load())
		}
	}

	body = `{"isSuccess":true,"data":[]}`
	if got, err := client.GetByID(99, 0); err != nil || got != nil {
		t.Fatalf("expected nil,nil for empty list, got route=%+v err=%v", got, err)
	}

	// Guards against older controllers ignoring the id filter.
	body = `{"isSuccess":true,"data":[{"id":7,"prefix":"10.0.7.0","prefix_length":24},{"id":42,"prefix":"10.0.42.0","prefix_length":24}]}`
	got, err := client.GetByID(42, 0)
	if err != nil || got == nil || got.ID != 42 {
		t.Fatalf("expected route 42, got route=%+v err=%v", got, err)
	}
	if got, err := client.GetByID(99, 0); err != nil || got != nil {
		t.Fatalf("expected nil,nil when id absent from list, got route=%+v err=%v", got, err)
	}
}

func TestGetByIDReturnsErrorsInsteadOfNil(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
	}{
		{name: "http503", status: http.StatusServiceUnavailable, body: `{"isSuccess":false,"message":"busy"}`},
		{name: "http403", status: http.StatusForbidden, body: `{"isSuccess":false,"message":"forbidden"}`},
		{name: "nullBody", status: http.StatusOK, body: `null`},
		{name: "unsuccessful200", status: http.StatusOK, body: `{"isSuccess":false,"message":"failed","data":null}`},
		{name: "unsuccessful200EmptyMessage", status: http.StatusOK, body: `{"isSuccess":false,"data":[]}`},
		{name: "nullData", status: http.StatusOK, body: `{"isSuccess":true,"data":null}`},
		{name: "missingData", status: http.StatusOK, body: `{"isSuccess":true}`},
		{name: "objectData", status: http.StatusOK, body: `{"isSuccess":true,"data":{"id":42}}`},
		{name: "nullElement", status: http.StatusOK, body: `{"isSuccess":true,"data":[null]}`},
		{name: "emptyObjectElement", status: http.StatusOK, body: `{"isSuccess":true,"data":[{}]}`},
		{name: "zeroIDElement", status: http.StatusOK, body: `{"isSuccess":true,"data":[{"id":0}]}`},
		{name: "negativeIDElement", status: http.StatusOK, body: `{"isSuccess":true,"data":[{"id":-5}]}`},
		{name: "mixedValidAndNullElement", status: http.StatusOK, body: `{"isSuccess":true,"data":[{"id":42},null]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			got, err := client.GetByID(42, 0)
			if err == nil || got != nil {
				t.Fatalf("expected error, got route=%+v err=%v", got, err)
			}
		})
	}
}
