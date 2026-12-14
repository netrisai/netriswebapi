package v2

import (
	nethttp "net/http"
	"net/http/httptest"
	"testing"
)

type getByIDTarget struct {
	name                 string
	allowEmpty200        bool
	legacy500NotFoundMsg string
	call                 func(c *Clientset, id int) (int, bool, error)
}

func getByIDTargets() []getByIDTarget {
	return []getByIDTarget{
		{
			name:                 "vnet",
			legacy500NotFoundMsg: "Please provide a valid v-net.",
			call: func(c *Clientset, id int) (int, bool, error) {
				item, err := c.VNet().GetByID(id)
				if item == nil {
					return 0, true, err
				}
				return item.ID, false, err
			},
		},
		{
			name:                 "port",
			legacy500NotFoundMsg: "Invalid port ID",
			call: func(c *Clientset, id int) (int, bool, error) {
				item, err := c.Port().GetByID(id)
				if item == nil {
					return 0, true, err
				}
				return item.ID, false, err
			},
		},
		{
			name: "link",
			call: func(c *Clientset, id int) (int, bool, error) {
				item, err := c.Link().GetByID(id)
				if item == nil {
					return 0, true, err
				}
				return item.ID, false, err
			},
		},
		{
			name: "nat",
			call: func(c *Clientset, id int) (int, bool, error) {
				item, err := c.NAT().GetByID(id)
				if item == nil {
					return 0, true, err
				}
				return item.ID, false, err
			},
		},
		{
			name: "servercluster",
			call: func(c *Clientset, id int) (int, bool, error) {
				item, err := c.ServerCluster().GetByID(id)
				if item == nil {
					return 0, true, err
				}
				return item.ID, false, err
			},
		},
		{
			name: "serverclustertemplate",
			call: func(c *Clientset, id int) (int, bool, error) {
				item, err := c.ServerClusterTemplate().GetByID(id)
				if item == nil {
					return 0, true, err
				}
				return item.ID, false, err
			},
		},
		{
			name:          "inventory",
			allowEmpty200: true,
			call: func(c *Clientset, id int) (int, bool, error) {
				item, err := c.Inventory().GetByID(id)
				if item == nil {
					return 0, true, err
				}
				return item.ID, false, err
			},
		},
		{
			name:          "dhcp",
			allowEmpty200: true,
			call: func(c *Clientset, id int) (int, bool, error) {
				item, err := c.DHCP().GetByID(id)
				if item == nil {
					return 0, true, err
				}
				return item.ID, false, err
			},
		},
		{
			name:          "l4lb",
			allowEmpty200: true,
			call: func(c *Clientset, id int) (int, bool, error) {
				item, err := c.L4LB().GetByID(id)
				if item == nil {
					return 0, true, err
				}
				return item.ID, false, err
			},
		},
		{
			name:          "roh",
			allowEmpty200: true,
			call: func(c *Clientset, id int) (int, bool, error) {
				item, err := c.ROH().GetByID(id)
				if item == nil {
					return 0, true, err
				}
				return item.ID, false, err
			},
		},
	}
}

func TestClientsGetByID(t *testing.T) {
	errorCases := []struct {
		name       string
		statusCode int
		body       string
	}{
		{"500 generic", nethttp.StatusInternalServerError, `{"isSuccess":false,"message":"DB error"}`},
		{"500 errors array", nethttp.StatusInternalServerError, `{"isSuccess":false,"message":"DB error","errors":[]}`},
		{"500 errors string", nethttp.StatusInternalServerError, `{"isSuccess":false,"message":"DB error","errors":"unexpected"}`},
		{"500 errors null", nethttp.StatusInternalServerError, `{"isSuccess":false,"message":"DB error","errors":null}`},
		{"500 errors other map", nethttp.StatusInternalServerError, `{"isSuccess":false,"message":"DB error","errors":{"other":123}}`},
		{"500 plain text", nethttp.StatusInternalServerError, `Internal Server Error`},
		{"502 bad gateway", nethttp.StatusBadGateway, `Bad Gateway`},
		{"503 service unavailable", nethttp.StatusServiceUnavailable, `Service Unavailable`},
		{"504 gateway timeout", nethttp.StatusGatewayTimeout, `Gateway Timeout`},
		{"401 unauthorized", nethttp.StatusUnauthorized, `{"isSuccess":false,"message":"Unauthorized"}`},
		{"403 forbidden", nethttp.StatusForbidden, `{"isSuccess":false,"message":"Forbidden"}`},
		{"200 malformed json", nethttp.StatusOK, `{"isSuccess":true,`},
		{"200 null body", nethttp.StatusOK, `null`},
		{"200 isSuccess false", nethttp.StatusOK, `{"isSuccess":false,"data":{"id":42}}`},
		{"200 decode error", nethttp.StatusOK, `{"isSuccess":true,"data":"not-an-object"}`},
	}

	for _, target := range getByIDTargets() {
		target := target
		t.Run(target.name, func(t *testing.T) {
			t.Run("200 valid", func(t *testing.T) {
				srv := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
					w.WriteHeader(nethttp.StatusOK)
					_, _ = w.Write([]byte(`{"isSuccess":true,"data":{"id":42}}`))
				}))
				defer srv.Close()

				cs, err := Client(srv.URL, "user", "pass", 5)
				if err != nil {
					t.Fatalf("Client: %v", err)
				}
				gotID, isNil, err := target.call(cs, 42)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if isNil || gotID != 42 {
					t.Fatalf("expected ID 42, got nil=%v id=%d", isNil, gotID)
				}
			})

			t.Run("200 mismatched id", func(t *testing.T) {
				srv := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
					w.WriteHeader(nethttp.StatusOK)
					_, _ = w.Write([]byte(`{"isSuccess":true,"data":{"id":99}}`))
				}))
				defer srv.Close()

				cs, err := Client(srv.URL, "user", "pass", 5)
				if err != nil {
					t.Fatalf("Client: %v", err)
				}
				gotID, isNil, err := target.call(cs, 42)
				if err == nil {
					t.Fatalf("expected error for mismatched ID, got nil (nil=%v id=%d)", isNil, gotID)
				}
				if !isNil {
					t.Fatalf("expected nil item on mismatched ID error, got id=%d", gotID)
				}
			})

			t.Run("404 not found", func(t *testing.T) {
				srv := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
					w.WriteHeader(nethttp.StatusNotFound)
					_, _ = w.Write([]byte(`{"isSuccess":false,"message":"Not found"}`))
				}))
				defer srv.Close()

				cs, err := Client(srv.URL, "user", "pass", 5)
				if err != nil {
					t.Fatalf("Client: %v", err)
				}
				_, isNil, err := target.call(cs, 42)
				if err != nil {
					t.Fatalf("expected nil error on 404, got: %v", err)
				}
				if !isNil {
					t.Fatalf("expected nil item on 404")
				}
			})

			for _, emptyCase := range []struct {
				name string
				body string
			}{
				{"200 empty object", `{"isSuccess":true,"data":{}}`},
				{"200 null data", `{"isSuccess":true,"data":null}`},
			} {
				t.Run(emptyCase.name, func(t *testing.T) {
					srv := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
						w.WriteHeader(nethttp.StatusOK)
						_, _ = w.Write([]byte(emptyCase.body))
					}))
					defer srv.Close()

					cs, err := Client(srv.URL, "user", "pass", 5)
					if err != nil {
						t.Fatalf("Client: %v", err)
					}
					gotID, isNil, err := target.call(cs, 42)
					if target.allowEmpty200 {
						if err != nil {
							t.Fatalf("expected nil error on %s, got: %v", emptyCase.name, err)
						}
						if !isNil && gotID != 0 {
							t.Fatalf("expected nil or zero-ID item, got id=%d", gotID)
						}
					} else {
						if err == nil {
							t.Fatalf("expected error on %s, got nil (isNil=%v, id=%d)", emptyCase.name, isNil, gotID)
						}
					}
				})
			}

			if target.legacy500NotFoundMsg != "" {
				for _, legacyCase := range []struct {
					name string
					body string
				}{
					{"legacy 500 message", `{"isSuccess":false,"message":"` + target.legacy500NotFoundMsg + `"}`},
					{"legacy 500 errors.error", `{"isSuccess":false,"errors":{"error":"` + target.legacy500NotFoundMsg + `"}}`},
					{"legacy 500 message with errors array", `{"isSuccess":false,"message":"` + target.legacy500NotFoundMsg + `","errors":[]}`},
					{"legacy 500 message with errors string", `{"isSuccess":false,"message":"` + target.legacy500NotFoundMsg + `","errors":"detail"}`},
					{"legacy 500 message with errors null", `{"isSuccess":false,"message":"` + target.legacy500NotFoundMsg + `","errors":null}`},
					{"legacy 500 message with errors other map", `{"isSuccess":false,"message":"` + target.legacy500NotFoundMsg + `","errors":{"other":123}}`},
				} {
					t.Run(legacyCase.name, func(t *testing.T) {
						srv := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
							w.WriteHeader(nethttp.StatusInternalServerError)
							_, _ = w.Write([]byte(legacyCase.body))
						}))
						defer srv.Close()

						cs, err := Client(srv.URL, "user", "pass", 5)
						if err != nil {
							t.Fatalf("Client: %v", err)
						}
						_, isNil, err := target.call(cs, 42)
						if err != nil {
							t.Fatalf("expected nil error on %s, got: %v", legacyCase.name, err)
						}
						if !isNil {
							t.Fatalf("expected nil item on %s", legacyCase.name)
						}
					})
				}
			}

			for _, ec := range errorCases {
				ec := ec
				t.Run(ec.name, func(t *testing.T) {
					srv := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
						w.WriteHeader(ec.statusCode)
						_, _ = w.Write([]byte(ec.body))
					}))
					defer srv.Close()

					cs, err := Client(srv.URL, "user", "pass", 5)
					if err != nil {
						t.Fatalf("Client: %v", err)
					}
					_, _, err = target.call(cs, 42)
					if err == nil {
						t.Fatalf("expected error for %s, got nil", ec.name)
					}
				})
			}

			t.Run("connection closed", func(t *testing.T) {
				srv := httptest.NewServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {}))
				url := srv.URL
				srv.Close()

				cs, err := Client(url, "user", "pass", 5)
				if err != nil {
					t.Fatalf("Client: %v", err)
				}
				_, _, err = target.call(cs, 42)
				if err == nil {
					t.Fatalf("expected error on closed server, got nil")
				}
			})
		})
	}
}
