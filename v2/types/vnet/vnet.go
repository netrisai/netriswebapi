/*
Copyright 2021. Netris, Inc.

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

package vnet

import (
	"encoding/json"
	"fmt"
	nethttp "net/http"
	"strconv"

	"github.com/netrisai/netriswebapi/http"
	v2address "github.com/netrisai/netriswebapi/http/addresses/v2"
)

type VNetClient struct {
	client *http.HTTPCred
}

func New(c *http.HTTPCred) *VNetClient {
	return &VNetClient{c}
}

func parseAPIVnets(APIResult *http.APIResponse) ([]*VNet, error) {
	var items []*VNet
	err := http.Decode(APIResult.Data, &items)
	if err != nil {
		return items, fmt.Errorf("{parseAPIVnet} %s", err)
	}
	return items, nil
}

func parseAPIVnet(APIResult *http.APIResponse) (*VNetDetailed, error) {
	var items *VNetDetailed
	err := http.Decode(APIResult.Data, &items)
	if err != nil {
		return items, fmt.Errorf("{parseAPIVnet} %s", err)
	}
	return items, nil
}

func (c *VNetClient) Get() ([]*VNet, error) {
	address := c.client.URL.String() + v2address.VNetBase
	APIResult, err := c.client.Get(address)
	if err != nil {
		return nil, fmt.Errorf("{GetVNet} %s", err)
	}

	items, err := parseAPIVnets(APIResult)
	if err != nil {
		return nil, fmt.Errorf("{GetVNet} %s", err)
	}
	return items, nil
}

func (c *VNetClient) GetByVPC(vpcid int) ([]*VNet, error) {
	address := c.client.URL.String() + v2address.VNetBase + fmt.Sprintf("?filterByVpc=%d", vpcid)
	APIResult, err := c.client.Get(address)
	if err != nil {
		return nil, fmt.Errorf("{GetVNet} %s", err)
	}

	items, err := parseAPIVnets(APIResult)
	if err != nil {
		return nil, fmt.Errorf("{GetVNet} %s", err)
	}
	return items, nil
}

func (c *VNetClient) GetWithUnmanaged() ([]*VNet, error) {
	address := c.client.URL.String() + v2address.VNetBase + "?unmanaged=true"
	APIResult, err := c.client.Get(address)
	if err != nil {
		return nil, fmt.Errorf("{GetWithUnmanaged} %s", err)
	}

	items, err := parseAPIVnets(APIResult)
	if err != nil {
		return nil, fmt.Errorf("{GetWithUnmanaged} %s", err)
	}
	return items, nil
}

// GetByID returns nil when the API responds with HTTP 404 or the legacy HTTP 500 not-found error.
func (c *VNetClient) GetByID(id int) (*VNetDetailed, error) {
	address := c.client.URL.String() + v2address.VNetBase + "/" + strconv.Itoa(id)
	reply, err := c.client.GetRequest(address)
	if err != nil {
		return nil, fmt.Errorf("{GetByID} %s", err)
	}
	if reply.StatusCode == nethttp.StatusNotFound {
		return nil, nil
	}
	if reply.StatusCode == nethttp.StatusInternalServerError {
		if isLegacyNotFound(reply.Data, "Please provide a valid v-net.") {
			return nil, nil
		}
	}
	if reply.StatusCode != nethttp.StatusOK {
		return nil, fmt.Errorf("{GetByID} HTTP status %d: %s", reply.StatusCode, reply.Data)
	}
	APIResult, err := reply.Parse()
	if err != nil {
		return nil, fmt.Errorf("{GetByID} %s", err)
	}
	if APIResult == nil || !APIResult.IsSuccess {
		return nil, fmt.Errorf("{GetByID} invalid API response: %s", reply.Data)
	}

	vnet, err := parseAPIVnet(APIResult)
	if err != nil {
		return nil, fmt.Errorf("{GetByID} %s", err)
	}
	if vnet == nil || vnet.ID <= 0 {
		return nil, fmt.Errorf("{GetByID} invalid response data")
	}
	if vnet.ID != id {
		return nil, fmt.Errorf("{GetByID} mismatched ID: requested %d, got %d", id, vnet.ID)
	}
	return vnet, nil
}

func isLegacyNotFound(data []byte, msg string) bool {
	var body struct {
		Message string          `json:"message"`
		Errors  json.RawMessage `json:"errors"`
	}
	if err := json.Unmarshal(data, &body); err != nil {
		return false
	}
	if body.Message == msg {
		return true
	}
	if len(body.Errors) > 0 {
		var apiErr struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(body.Errors, &apiErr); err == nil && apiErr.Error == msg {
			return true
		}
	}
	return false
}

// AddVNet .
func (c *VNetClient) Add(vnet *VNetAdd) (reply http.HTTPReply, err error) {
	js, err := json.Marshal(vnet)
	if err != nil {
		return reply, err
	}

	address := c.client.URL.String() + v2address.VNetBase
	reply, err = c.client.Post(address, js)
	if err != nil {
		return reply, err
	}

	return reply, nil
}

// UpdateVNet .
func (c *VNetClient) Update(id int, vnet *VNetUpdate) (reply http.HTTPReply, err error) {
	js, err := json.Marshal(vnet)
	if err != nil {
		return http.HTTPReply{}, fmt.Errorf("{UpdateVNet} %s", err)
	}
	address := c.client.URL.String() + v2address.VNetBase + "/" + strconv.Itoa(id)
	reply, err = c.client.Put(address, js)
	if err != nil {
		return reply, fmt.Errorf("{UpdateVNet} %s", err)
	}

	return reply, nil
}

// DeleteVNet .
func (c *VNetClient) Delete(id int) (reply http.HTTPReply, err error) {
	address := c.client.URL.String() + v2address.VNetBase + "/" + strconv.Itoa(id)
	reply, err = c.client.Delete(address, nil)
	if err != nil {
		return reply, err
	}

	return reply, nil
}
