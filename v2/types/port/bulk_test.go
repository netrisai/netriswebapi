package port

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	nhttp "github.com/netrisai/netriswebapi/http"
)

type seen struct {
	method, path, query string
	body                map[string]interface{}
}

func portServer(t *testing.T, reply string, got *seen) *PortClient {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got.method, got.path, got.query = r.Method, r.URL.Path, r.URL.RawQuery
		got.body = nil
		_ = json.Unmarshal(b, &got.body)
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	cred, err := nhttp.NewHTTPCredentials(srv.URL, "u", "p", 5)
	if err != nil {
		t.Fatal(err)
	}
	return New(cred)
}

func TestCreateAndUpdateBulkSendPortsAndAtomic(t *testing.T) {
	var got seen
	c := portServer(t, `{"data":[{"index":0,"id":5}],"meta":{"atomic":true}}`, &got)

	item := &PortBulkItem{SwitchID: 3, Port: "swp1"}
	item.Description = "d"
	reply, err := c.CreateBulk([]*PortBulkItem{item}, true)
	if err != nil {
		t.Fatal(err)
	}
	if got.method != "POST" || got.path != "/api/v2/ports/bulk" || got.body["atomic"] != true {
		t.Fatalf("unexpected request %+v", got)
	}
	sent := got.body["ports"].([]interface{})[0].(map[string]interface{})
	if sent["switchId"].(float64) != 3 || sent["port"] != "swp1" || sent["description"] != "d" {
		t.Fatalf("unexpected port %v", sent)
	}
	if len(reply.Results) != 1 || reply.Results[0].ID != 5 {
		t.Fatalf("unexpected reply %+v", reply)
	}

	if _, err := c.UpdateBulk([]*PortBulkItem{{PortUpdate: PortUpdate{ID: 5}}}, false); err != nil {
		t.Fatal(err)
	}
	if got.method != "PUT" || got.body["atomic"] != false {
		t.Fatalf("unexpected request %+v", got)
	}
	if _, ok := got.body["ports"].([]interface{})[0].(map[string]interface{})["switchId"]; ok {
		t.Fatalf("switchId must be omitted when the port is addressed by id: %v", got.body)
	}
}

func TestDeleteBulkSendsIDs(t *testing.T) {
	var got seen
	c := portServer(t, `{"data":[{"index":0,"id":5},{"index":1,"id":6}]}`, &got)
	if _, err := c.DeleteBulk([]int{5, 6}, false); err != nil {
		t.Fatal(err)
	}
	if got.method != "DELETE" || got.path != "/api/v2/ports/bulk" {
		t.Fatalf("unexpected request %+v", got)
	}
	ids := got.body["ids"].([]interface{})
	if len(ids) != 2 || ids[1].(float64) != 6 {
		t.Fatalf("unexpected ids %v", ids)
	}
}

func TestGetByIDsUsesFilterID(t *testing.T) {
	var got seen
	c := portServer(t, `{"data":[]}`, &got)
	if list, err := c.GetByIDs(nil); err != nil || list != nil {
		t.Fatalf("expected no request for no ids, got %v %v", list, err)
	}
	if _, err := c.GetByIDs([]int{4, 9}); err != nil {
		t.Fatal(err)
	}
	if got.path != "/api/v2/ports" || got.query != "filterId=4&filterId=9" {
		t.Fatalf("unexpected request %+v", got)
	}
}

func TestGetBySwIdsSendsEverySwitch(t *testing.T) {
	var got seen
	c := portServer(t, `{"data":[{"id":7,"port":"swp1"},{"id":8,"port":"swp2"}],"isSuccess":true}`, &got)
	list, err := c.GetBySwIds([]int{11, 12})
	if err != nil {
		t.Fatal(err)
	}
	if got.method != "GET" || got.path != "/api/v2/ports" || got.query != "switchID=11&switchID=12" {
		t.Fatalf("unexpected request %+v", got)
	}
	if len(list) != 2 || list[0].ID != 7 {
		t.Fatalf("unexpected ports %+v", list)
	}
}

func TestGetBySwIdsOldControllerRejectsList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"data":null,"errors":{"switchID":"\"switchID\" must be a number"},"isSuccess":false}`))
	}))
	t.Cleanup(srv.Close)
	cred, err := nhttp.NewHTTPCredentials(srv.URL, "u", "p", 5)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(cred).GetBySwIds([]int{1, 2}); err != ErrSwitchListUnsupported {
		t.Fatalf("want ErrSwitchListUnsupported, got %v", err)
	}
}
