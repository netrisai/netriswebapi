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

package port

import (
	"encoding/json"
	"fmt"
	nethttp "net/http"
	"net/url"
	"strconv"

	"github.com/netrisai/netriswebapi/http"
	v2address "github.com/netrisai/netriswebapi/http/addresses/v2"
)

type PortClient struct {
	client *http.HTTPCred
}

type GetPortsOptions struct {
	Sites      []int
	SwitchID   int
	FilterPort string
	PortName   string
	Page       *int
	Limit      *int
}

func New(c *http.HTTPCred) *PortClient {
	return &PortClient{c}
}

func parse(APIResult *http.APIResponse) ([]*Port, error) {
	var items []*Port
	err := http.Decode(APIResult.Data, &items)
	if err != nil {
		return items, fmt.Errorf("{parseAPIVnet} %s", err)
	}
	return items, nil
}

func (c *PortClient) Get() ([]*Port, error) {
	address := c.client.URL.String() + v2address.Ports
	APIResult, err := c.client.Get(address)
	if err != nil {
		return nil, fmt.Errorf("{GetPorts} %s", err)
	}

	items, err := parse(APIResult)
	if err != nil {
		return nil, fmt.Errorf("{GetPorts} %s", err)
	}
	return items, nil
}

func (c *PortClient) GetBySites(sites []int) ([]*Port, error) {
	siteList := ""
	for _, s := range sites {
		siteList += fmt.Sprintf("filterBySites[]=%d&", s)
	}

	address := c.client.URL.String() + v2address.Ports + "?useSites=true&" + siteList
	APIResult, err := c.client.Get(address)
	if err != nil {
		return nil, fmt.Errorf("{GetPortsBySites} %s", err)
	}

	items, err := parse(APIResult)
	if err != nil {
		return nil, fmt.Errorf("{GetPortsBySites} %s", err)
	}
	return items, nil
}

func (c *PortClient) GetByParams(opts GetPortsOptions) ([]*Port, int, error) {
	params := url.Values{}
	total := 0

	if opts.SwitchID > 0 {
		params.Set("switchID", fmt.Sprintf("%d", opts.SwitchID))
	}

	if opts.FilterPort != "" {
		params.Set("filterPort", opts.FilterPort)
	}

	if opts.PortName != "" {
		params.Set("portName", opts.PortName)
	}

	if len(opts.Sites) > 0 {
		params.Set("useSites", "true")
	}

	for _, s := range opts.Sites {
		params.Add("filterBySites[]", strconv.Itoa(s))
	}

	if opts.Page != nil {
		params.Set("page", strconv.Itoa(*opts.Page))
	}

	if opts.Limit != nil {
		params.Set("limit", strconv.Itoa(*opts.Limit))
	}

	address := c.client.URL.String() + v2address.Ports + "?" + params.Encode()
	APIResult, err := c.client.Get(address)
	if err != nil {
		return nil, total, fmt.Errorf("{GetPortsBySites} %s", err)
	}

	items, err := parse(APIResult)
	if err != nil {
		return nil, total, fmt.Errorf("{GetPortsBySites} %s", err)
	}

	total = APIResult.Meta.TotalDocs

	return items, total, nil
}

func (c *PortClient) GetBySwName(swname string) ([]*Port, error) {
	address := c.client.URL.String() + v2address.Ports + "?filterSwitchName=" + swname
	APIResult, err := c.client.Get(address)
	if err != nil {
		return nil, fmt.Errorf("{GetBySwName} %s", err)
	}

	items, err := parse(APIResult)
	if err != nil {
		return nil, fmt.Errorf("{GetBySwName} %s", err)
	}
	return items, nil
}

func (c *PortClient) GetBySwId(swId int) ([]*Port, error) {
	address := c.client.URL.String() + v2address.Ports + fmt.Sprintf("?switchID=%d", swId)
	APIResult, err := c.client.Get(address)
	if err != nil {
		return nil, fmt.Errorf("{GetBySwId} %s", err)
	}

	items, err := parse(APIResult)
	if err != nil {
		return nil, fmt.Errorf("{GetBySwId} %s", err)
	}
	return items, nil
}

// GetByID returns nil when the API responds with HTTP 404 or the legacy HTTP 500 not-found error.
func (c *PortClient) GetByID(id int) (*Port, error) {
	address := c.client.URL.String() + v2address.Ports + "/" + strconv.Itoa(id)
	reply, err := c.client.GetRequest(address)
	if err != nil {
		return nil, fmt.Errorf("{GetByID} %s", err)
	}
	if reply.StatusCode == nethttp.StatusNotFound {
		return nil, nil
	}
	if reply.StatusCode == nethttp.StatusInternalServerError {
		if isLegacyNotFound(reply.Data, "Invalid port ID") {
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

	var port *Port
	err = http.Decode(APIResult.Data, &port)
	if err != nil {
		return nil, fmt.Errorf("{GetByID} %s", err)
	}
	if port == nil || port.ID <= 0 {
		return nil, fmt.Errorf("{GetByID} invalid response data")
	}
	if port.ID != id {
		return nil, fmt.Errorf("{GetByID} mismatched ID: requested %d, got %d", id, port.ID)
	}
	return port, nil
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

func (c *PortClient) UpdateList(ports []*PortUpdate) (reply http.HTTPReply, err error) {
	str := struct {
		Ports []*PortUpdate `json:"ports"`
	}{ports}
	js, err := json.Marshal(str)
	if err != nil {
		return http.HTTPReply{}, fmt.Errorf("{UpdateList} %s", err)
	}
	address := c.client.URL.String() + v2address.Ports
	reply, err = c.client.Put(address, js)
	if err != nil {
		return reply, fmt.Errorf("{UpdateList} %s", err)
	}

	return reply, nil
}

func (c *PortClient) DeleteList(ports []*IDName) (reply http.HTTPReply, err error) {
	js, err := json.Marshal(ports)
	if err != nil {
		return http.HTTPReply{}, fmt.Errorf("{DeleteList} %s", err)
	}

	address := c.client.URL.String() + v2address.Ports
	reply, err = c.client.Delete(address, js)
	if err != nil {
		return reply, err
	}

	return reply, nil
}

func (c *PortClient) Delete(id int) (reply http.HTTPReply, err error) {
	address := c.client.URL.String() + v2address.Ports + "/" + strconv.Itoa(id)
	reply, err = c.client.Delete(address, nil)
	if err != nil {
		return reply, err
	}

	return reply, nil
}

func (c *PortClient) Update(id int, port *PortUpdate) (reply http.HTTPReply, err error) {
	js, err := json.Marshal(port)
	if err != nil {
		return http.HTTPReply{}, fmt.Errorf("{Update} %s", err)
	}
	address := c.client.URL.String() + v2address.Ports + "/" + strconv.Itoa(id)
	reply, err = c.client.Put(address, js)
	if err != nil {
		return reply, fmt.Errorf("{Update} %s", err)
	}

	return reply, nil
}

func (c *PortClient) GetExtenstion() ([]*PortExtension, error) {
	address := c.client.URL.String() + v2address.PortExtensions
	APIResult, err := c.client.Get(address)
	if err != nil {
		return nil, fmt.Errorf("{GetExtenstion} %s", err)
	}

	var items []*PortExtension
	err = http.Decode(APIResult.Data, &items)
	if err != nil {
		return items, fmt.Errorf("{GetExtenstion} %s", err)
	}
	return items, nil
}

func (c *PortClient) DeleteExtension(id int) (reply http.HTTPReply, err error) {
	address := c.client.URL.String() + v2address.PortExtensions + "/" + strconv.Itoa(id)
	reply, err = c.client.Delete(address, nil)
	if err != nil {
		return reply, err
	}

	return reply, nil
}

func (c *PortClient) AddToLAG(port *PortLAG) (reply http.HTTPReply, err error) {
	js, err := json.Marshal(port)
	if err != nil {
		return reply, err
	}

	address := c.client.URL.String() + v2address.PortLAG
	reply, err = c.client.Post(address, js)
	if err != nil {
		return reply, err
	}

	return reply, nil
}

func (c *PortClient) FreeUP(ports []*IDName) (reply http.HTTPReply, err error) {
	js, err := json.Marshal(ports)
	if err != nil {
		return http.HTTPReply{}, fmt.Errorf("{FreeUP} %s", err)
	}
	address := c.client.URL.String() + v2address.PortFreeUP
	reply, err = c.client.Put(address, js)
	if err != nil {
		return reply, fmt.Errorf("{FreeUP} %s", err)
	}

	return reply, nil
}
