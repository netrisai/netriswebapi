package http

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func bulkServer(t *testing.T, status int, reply string, got *map[string]interface{}) *HTTPCred {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/api/v2/link/bulk" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, got)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	cred, err := NewHTTPCredentials(srv.URL, "u", "p", 5)
	if err != nil {
		t.Fatal(err)
	}
	return cred
}

func TestBulkParsesResultsAndMeta(t *testing.T) {
	var body map[string]interface{}
	cred := bulkServer(t, 400, `{"data":[{"index":0,"id":7},{"index":1,"statusCode":404,"errors":{"error":"Link not found."}},{"index":2,"skipped":true}],
		"message":"1 of 3 links failed","meta":{"atomic":true,"rolledBack":true,"failed":1,"skipped":1,"succeeded":0}}`, &body)

	reply, err := cred.Bulk("PUT", cred.URL.String()+"/api/v2/link/bulk", map[string]interface{}{"links": []int{1}, "atomic": true})
	if err != nil {
		t.Fatal(err)
	}
	if reply.StatusCode != 400 || reply.Message != "1 of 3 links failed" || len(reply.Results) != 3 {
		t.Fatalf("unexpected reply %+v", reply)
	}
	if !reply.Meta.Atomic || !reply.Meta.RolledBack || reply.Meta.Failed != 1 || reply.Meta.Skipped != 1 {
		t.Fatalf("unexpected meta %+v", reply.Meta)
	}
	if reply.Results[0].ID != 7 || reply.Results[0].Failed() {
		t.Fatalf("unexpected first result %+v", reply.Results[0])
	}
	if !reply.Results[1].Failed() || reply.Results[1].StatusCode != 404 || reply.Results[1].Error() != "Link not found." {
		t.Fatalf("unexpected second result %+v", reply.Results[1])
	}
	if !reply.Results[2].Skipped {
		t.Fatalf("expected the third result to be skipped")
	}
	if body["atomic"] != true {
		t.Fatalf("unexpected request body %v", body)
	}
}

func TestBulkKeepsNonJSONReplies(t *testing.T) {
	var body map[string]interface{}
	cred := bulkServer(t, 502, `<html>bad gateway</html>`, &body)
	reply, err := cred.Bulk("PUT", cred.URL.String()+"/api/v2/link/bulk", map[string]interface{}{})
	if err != nil {
		t.Fatal(err)
	}
	if reply.StatusCode != 502 || reply.Message != "<html>bad gateway</html>" || reply.Results != nil {
		t.Fatalf("unexpected reply %+v", reply)
	}
}

func TestBulkResultErrorJoinsFieldsInOrder(t *testing.T) {
	r := BulkResult{Errors: map[string]interface{}{"mtu": "too big", "error": "invalid", "fec": "bad"}}
	if got := r.Error(); got != "invalid; fec: bad; mtu: too big" {
		t.Fatalf("got %q", got)
	}
}
