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
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/netrisai/netriswebapi/http"
	v2address "github.com/netrisai/netriswebapi/http/addresses/v2"
)

type PortBulkItem struct {
	PortUpdate
	SwitchID int    `json:"switchId,omitempty"`
	Port     string `json:"port,omitempty"`
}

func (c *PortClient) CreateBulk(ports []*PortBulkItem, atomic bool) (*http.BulkReply, error) {
	return c.bulk("POST", ports, atomic)
}

func (c *PortClient) UpdateBulk(ports []*PortBulkItem, atomic bool) (*http.BulkReply, error) {
	return c.bulk("PUT", ports, atomic)
}

func (c *PortClient) DeleteBulk(ids []int, atomic bool) (*http.BulkReply, error) {
	body := struct {
		IDs    []int `json:"ids"`
		Atomic bool  `json:"atomic"`
	}{ids, atomic}
	return c.client.Bulk("DELETE", c.client.URL.String()+v2address.PortsBulk, body)
}

func (c *PortClient) bulk(method string, ports []*PortBulkItem, atomic bool) (*http.BulkReply, error) {
	body := struct {
		Ports  []*PortBulkItem `json:"ports"`
		Atomic bool            `json:"atomic"`
	}{ports, atomic}
	return c.client.Bulk(method, c.client.URL.String()+v2address.PortsBulk, body)
}

func (c *PortClient) GetByIDs(ids []int) ([]*Port, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	params := url.Values{}
	for _, id := range ids {
		params.Add("filterId", strconv.Itoa(id))
	}
	APIResult, err := c.client.Get(c.client.URL.String() + v2address.Ports + "?" + params.Encode())
	if err != nil {
		return nil, fmt.Errorf("{GetByIDs} %s", err)
	}
	return parse(APIResult)
}

var ErrSwitchListUnsupported = errors.New("the Netris Controller does not support reading the ports of several switches in one request")

func (c *PortClient) GetBySwIds(swIds []int) ([]*Port, error) {
	if len(swIds) == 0 {
		return nil, nil
	}
	params := url.Values{}
	for _, id := range swIds {
		params.Add("switchID", strconv.Itoa(id))
	}
	reply, err := c.client.GetRequest(c.client.URL.String() + v2address.Ports + "?" + params.Encode())
	if err != nil {
		return nil, fmt.Errorf("{GetBySwIds} %s", err)
	}
	if reply.StatusCode == 400 && len(swIds) > 1 && strings.Contains(string(reply.Data), "switchID") {
		return nil, ErrSwitchListUnsupported
	}
	if reply.StatusCode != 200 {
		return nil, fmt.Errorf("{GetBySwIds} HTTP %d %s", reply.StatusCode, reply.Data)
	}
	result, err := http.ParseAPIResponse(reply.Data)
	if err != nil {
		return nil, fmt.Errorf("{GetBySwIds} %s", err)
	}
	return parse(result)
}
