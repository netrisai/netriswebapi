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

package vpcpeerings

import (
	"encoding/json"
	nethttp "net/http"
	"net/http/httptest"
	"testing"

	"github.com/netrisai/netriswebapi/http"
)

func newTestClient(t *testing.T, handler nethttp.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	cred, err := http.NewHTTPCredentials(srv.URL, "user", "pass", 5)
	if err != nil {
		t.Fatalf("NewHTTPCredentials: %v", err)
	}
	return New(cred)
}

func TestGetByID(t *testing.T) {
	t.Run("200 with vpcA and vpcB names", func(t *testing.T) {
		c := newTestClient(t, func(w nethttp.ResponseWriter, r *nethttp.Request) {
			if r.Method != nethttp.MethodGet || r.URL.Path != "/api/v2/vpc-peering/12" {
				t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			}
			w.WriteHeader(nethttp.StatusOK)
			_, _ = w.Write([]byte(`{
				"isSuccess": true,
				"data": {
					"id": 12,
					"name": "prod-to-dev",
					"vpcA": {
						"id": 1,
						"name": "prod-vpc",
						"prefixListInboundIPv4": "permit 10.0.0.0/8",
						"prefixListInboundIPv6": "permit 2001:db8::/32"
					},
					"vpcB": {
						"id": 2,
						"name": "dev-vpc",
						"prefixListInboundIPv4": "",
						"prefixListInboundIPv6": ""
					}
				}
			}`))
		})

		got, err := c.GetByID(12)
		if err != nil {
			t.Fatalf("GetByID returned unexpected error: %v", err)
		}
		if got == nil {
			t.Fatalf("GetByID returned nil item")
		}
		if got.ID != 12 || got.Name != "prod-to-dev" {
			t.Fatalf("unexpected item header: %+v", got)
		}
		if got.VpcA.ID != 1 || got.VpcA.Name != "prod-vpc" || got.VpcA.PrefixListInboundIPv4 != "permit 10.0.0.0/8" || got.VpcA.PrefixListInboundIPv6 != "permit 2001:db8::/32" {
			t.Fatalf("unexpected vpcA: %+v", got.VpcA)
		}
		if got.VpcB.ID != 2 || got.VpcB.Name != "dev-vpc" || got.VpcB.PrefixListInboundIPv4 != "" || got.VpcB.PrefixListInboundIPv6 != "" {
			t.Fatalf("unexpected vpcB: %+v", got.VpcB)
		}
	})

	t.Run("200 with numeric timestamps", func(t *testing.T) {
		c := newTestClient(t, func(w nethttp.ResponseWriter, r *nethttp.Request) {
			w.WriteHeader(nethttp.StatusOK)
			_, _ = w.Write([]byte(`{
				"isSuccess": true,
				"data": {
					"id": 15,
					"name": "ts-peer",
					"vpcA": {"id": 1, "name": "vpc-a", "prefixListInboundIPv4": "", "prefixListInboundIPv6": ""},
					"vpcB": {"id": 2, "name": "vpc-b", "prefixListInboundIPv4": "", "prefixListInboundIPv6": ""},
					"createdDate": 1700000000,
					"modifiedDate": 1700000000
				}
			}`))
		})

		got, err := c.GetByID(15)
		if err != nil {
			t.Fatalf("GetByID(numeric timestamps) returned unexpected error: %v", err)
		}
		if got == nil || got.ID != 15 {
			t.Fatalf("GetByID(numeric timestamps) item = %+v", got)
		}
		if got.CreatedDate != "1700000000" || got.ModifiedDate != "1700000000" {
			t.Fatalf("timestamps = (%q, %q), want (%q, %q)", got.CreatedDate, got.ModifiedDate, "1700000000", "1700000000")
		}
	})

	t.Run("404 returns nil nil", func(t *testing.T) {
		c := newTestClient(t, func(w nethttp.ResponseWriter, r *nethttp.Request) {
			w.WriteHeader(nethttp.StatusNotFound)
			_, _ = w.Write([]byte(`{"isSuccess":false,"message":"VPC Peering with id 99 not found."}`))
		})

		got, err := c.GetByID(99)
		if err != nil {
			t.Fatalf("GetByID(404) error = %v, want nil", err)
		}
		if got != nil {
			t.Fatalf("GetByID(404) item = %+v, want nil", got)
		}
	})

	t.Run("500 returns error", func(t *testing.T) {
		c := newTestClient(t, func(w nethttp.ResponseWriter, r *nethttp.Request) {
			w.WriteHeader(nethttp.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"isSuccess":false,"message":"internal error"}`))
		})

		got, err := c.GetByID(12)
		if err == nil {
			t.Fatalf("GetByID(500) error = nil, want error (got %+v)", got)
		}
		if got != nil {
			t.Fatalf("GetByID(500) item = %+v, want nil", got)
		}
	})

	t.Run("isSuccess false returns error", func(t *testing.T) {
		c := newTestClient(t, func(w nethttp.ResponseWriter, r *nethttp.Request) {
			w.WriteHeader(nethttp.StatusOK)
			_, _ = w.Write([]byte(`{"isSuccess":false,"message":"unexpected failure","data":null}`))
		})

		got, err := c.GetByID(12)
		if err == nil {
			t.Fatalf("GetByID(isSuccess:false) error = nil, want error (got %+v)", got)
		}
		if got != nil {
			t.Fatalf("GetByID(isSuccess:false) item = %+v, want nil", got)
		}
	})

	t.Run("non-positive id returns nil nil without request", func(t *testing.T) {
		for _, id := range []int{0, -1} {
			requests := 0
			c := newTestClient(t, func(w nethttp.ResponseWriter, r *nethttp.Request) {
				requests++
				w.WriteHeader(nethttp.StatusOK)
			})

			got, err := c.GetByID(id)
			if err != nil {
				t.Fatalf("GetByID(%d) error = %v, want nil", id, err)
			}
			if got != nil {
				t.Fatalf("GetByID(%d) item = %+v, want nil", id, got)
			}
			if requests != 0 {
				t.Fatalf("GetByID(%d) made %d requests, want 0", id, requests)
			}
		}
	})

	t.Run("mismatched id returns error", func(t *testing.T) {
		c := newTestClient(t, func(w nethttp.ResponseWriter, r *nethttp.Request) {
			w.WriteHeader(nethttp.StatusOK)
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":{"id":99,"name":"other-peer"}}`))
		})

		got, err := c.GetByID(42)
		if err == nil {
			t.Fatalf("GetByID(mismatch) error = nil, want error (got %+v)", got)
		}
		if got != nil {
			t.Fatalf("GetByID(mismatch) item = %+v, want nil", got)
		}
	})

	t.Run("empty data or zero id returns error", func(t *testing.T) {
		c := newTestClient(t, func(w nethttp.ResponseWriter, r *nethttp.Request) {
			w.WriteHeader(nethttp.StatusOK)
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":{"id":0}}`))
		})

		got, err := c.GetByID(12)
		if err == nil {
			t.Fatalf("GetByID(id:0) error = nil, want error (got %+v)", got)
		}
		if got != nil {
			t.Fatalf("GetByID(id:0) item = %+v, want nil", got)
		}
	})
}

func TestVPCPeeringWMarshalOmitsVPCName(t *testing.T) {
	payload := VPCPeeringW{
		Name: "peer-1",
		VpcA: VPCInfo{
			ID:                    10,
			Name:                  "prod-vpc",
			PrefixListInboundIPv4: "permit 10.0.0.0/8",
			PrefixListInboundIPv6: "",
		},
		VpcB: VPCInfo{
			ID:                    20,
			Name:                  "dev-vpc",
			PrefixListInboundIPv4: "",
			PrefixListInboundIPv6: "permit 2001:db8::/32",
		},
	}

	for _, tc := range []struct {
		name string
		val  interface{}
	}{
		{"value", payload},
		{"pointer", &payload},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.val)
			if err != nil {
				t.Fatalf("json.Marshal: %v", err)
			}

			var decoded struct {
				Name string                     `json:"name"`
				VpcA map[string]json.RawMessage `json:"vpcA"`
				VpcB map[string]json.RawMessage `json:"vpcB"`
			}
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Fatalf("json.Unmarshal: %v", err)
			}
			if decoded.Name != "peer-1" {
				t.Fatalf("top-level name = %q, want %q", decoded.Name, "peer-1")
			}
			if _, ok := decoded.VpcA["name"]; ok {
				t.Fatalf("vpcA must omit name even when populated: %s", raw)
			}
			if _, ok := decoded.VpcB["name"]; ok {
				t.Fatalf("vpcB must omit name even when populated: %s", raw)
			}
			for _, k := range []string{"id", "prefixListInboundIPv4", "prefixListInboundIPv6"} {
				if _, ok := decoded.VpcA[k]; !ok {
					t.Fatalf("vpcA missing %q: %s", k, raw)
				}
				if _, ok := decoded.VpcB[k]; !ok {
					t.Fatalf("vpcB missing %q: %s", k, raw)
				}
			}
		})
	}

	if payload.VpcA.Name != "prod-vpc" || payload.VpcB.Name != "dev-vpc" {
		t.Fatalf("MarshalJSON mutated caller struct: vpcA=%q vpcB=%q", payload.VpcA.Name, payload.VpcB.Name)
	}
}
