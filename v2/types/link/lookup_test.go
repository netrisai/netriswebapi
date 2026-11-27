package link

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	nhttp "github.com/netrisai/netriswebapi/http"
)

func lookupServer(t *testing.T, status int, reply string, got *map[string]interface{}) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v2/link/lookup" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, got)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	cred, err := nhttp.NewHTTPCredentials(srv.URL, "u", "p", 5)
	if err != nil {
		t.Fatal(err)
	}
	return New(cred)
}

func TestLookupSendsPortsAndIDs(t *testing.T) {
	var body map[string]interface{}
	c := lookupServer(t, 200, `{"data":[{"id":12,"local":{"id":3,"name":"swp1@a"},"remote":{"id":4,"name":"swp2@b"},"underlay":"enabled"}]}`, &body)
	links, err := c.Lookup([]string{"swp1@a"}, []int{12})
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 1 || links[0].Local.Name != "swp1@a" || links[0].Remote.ID != 4 {
		t.Fatalf("unexpected links %+v", links)
	}
	if body["ports"].([]interface{})[0] != "swp1@a" || body["ids"].([]interface{})[0].(float64) != 12 {
		t.Fatalf("unexpected body %v", body)
	}
}

func TestLookupOmitsEmptyLists(t *testing.T) {
	var body map[string]interface{}
	c := lookupServer(t, 200, `{"data":[]}`, &body)
	if _, err := c.Lookup(nil, []int{1}); err != nil {
		t.Fatal(err)
	}
	if _, ok := body["ports"]; ok {
		t.Fatalf("ports must be omitted, got %v", body)
	}
}

func TestLookupUnsupported(t *testing.T) {
	for _, status := range []int{404, 405} {
		var body map[string]interface{}
		c := lookupServer(t, status, `{"message":"not found"}`, &body)
		if _, err := c.Lookup([]string{"a@b"}, nil); !errors.Is(err, ErrLookupUnsupported) {
			t.Fatalf("status %d: expected ErrLookupUnsupported, got %v", status, err)
		}
	}
}

func TestLookupServerError(t *testing.T) {
	var body map[string]interface{}
	c := lookupServer(t, 500, `{"message":"boom"}`, &body)
	_, err := c.Lookup([]string{"a@b"}, nil)
	var le *LookupError
	if !errors.As(err, &le) || le.StatusCode != 500 || errors.Is(err, ErrLookupUnsupported) {
		t.Fatalf("expected a LookupError with status 500, got %v", err)
	}
}
