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

package inventory

import (
	"fmt"
	nethttp "net/http"
	"net/url"
	"strconv"

	"github.com/netrisai/netriswebapi/http"
	v2address "github.com/netrisai/netriswebapi/http/addresses/v2"
)

type InventoryClient struct {
	client *http.HTTPCred
}

type HardwareType string

const (
	HardwareTypeServer   HardwareType = "server"
	HardwareTypeSoftgate HardwareType = "softgate"
	HardwareTypeSwitch   HardwareType = "switch"
)

type InventoryGetParams struct {
	ShowHealth bool
	ShowCustom bool
	ShowLinks  bool
	Type       HardwareType
	Sites      []int64
}

func New(c *http.HTTPCred) *InventoryClient {
	return &InventoryClient{c}
}

func parseInventories(APIResult *http.APIResponse) ([]*HW, error) {
	var items []*HW
	err := http.Decode(APIResult.Data, &items)
	if err != nil {
		return items, fmt.Errorf("{parseInventories} %s", err)
	}
	return items, nil
}

func parseInventory(APIResult *http.APIResponse) (*HW, error) {
	var items *HW
	err := http.Decode(APIResult.Data, &items)
	if err != nil {
		return items, fmt.Errorf("{parseInventories} %s", err)
	}
	return items, nil
}

func (c *InventoryClient) Get() ([]*HW, error) {
	address := c.client.URL.String() + v2address.InventoryBase
	APIResult, err := c.client.Get(address)
	if err != nil {
		return nil, fmt.Errorf("{GetInventory} %s", err)
	}

	items, err := parseInventories(APIResult)
	if err != nil {
		return nil, fmt.Errorf("{GetInventory} %s", err)
	}
	return items, nil
}

func (c *InventoryClient) GetWithParams(params InventoryGetParams) ([]*HW, error) {
	address := c.client.URL.String() + v2address.InventoryBase

	query := url.Values{}

	if params.ShowHealth {
		query.Set("showHealth", strconv.FormatBool(true))
	}

	if params.ShowCustom {
		query.Set("showCustom", strconv.FormatBool(true))
	}

	if params.ShowLinks {
		query.Set("showLinks", strconv.FormatBool(true))
	}

	if params.Type != "" {
		switch params.Type {
		case HardwareTypeServer, HardwareTypeSoftgate, HardwareTypeSwitch:
			query.Set("type", string(params.Type))
		default:
			return nil, fmt.Errorf("{GetWithParams} invalid type %q (allowed: server, softgate, switch)", params.Type)
		}
	}

	for _, siteID := range params.Sites {
		query.Add("filterBySites[]", strconv.FormatInt(siteID, 10))
	}

	if encoded := query.Encode(); encoded != "" {
		address += "?" + encoded
	}

	APIResult, err := c.client.Get(address)
	if err != nil {
		return nil, fmt.Errorf("{GetWithParams} %s", err)
	}

	items, err := parseInventories(APIResult)
	if err != nil {
		return nil, fmt.Errorf("{GetWithParams} %s", err)
	}

	return items, nil
}

func (c *InventoryClient) GetSkipHealth() ([]*HW, error) {
	address := c.client.URL.String() + v2address.InventoryBase + "?showHealth=false"
	APIResult, err := c.client.Get(address)
	if err != nil {
		return nil, fmt.Errorf("{GetInventory} %s", err)
	}

	items, err := parseInventories(APIResult)
	if err != nil {
		return nil, fmt.Errorf("{GetInventory} %s", err)
	}
	return items, nil
}

// GetByID returns nil on HTTP 404, or a nil/zero-ID item when the API returns HTTP 200 with empty data.
func (c *InventoryClient) GetByID(id int) (*HW, error) {
	address := c.client.URL.String() + v2address.InventoryBase + "/" + strconv.Itoa(id)
	reply, err := c.client.GetRequest(address)
	if err != nil {
		return nil, fmt.Errorf("{GetInventoryByID} %s", err)
	}
	if reply.StatusCode == nethttp.StatusNotFound {
		return nil, nil
	}
	if reply.StatusCode != nethttp.StatusOK {
		return nil, fmt.Errorf("{GetInventoryByID} HTTP status %d: %s", reply.StatusCode, reply.Data)
	}
	APIResult, err := reply.Parse()
	if err != nil {
		return nil, fmt.Errorf("{GetInventoryByID} %s", err)
	}
	if APIResult == nil || !APIResult.IsSuccess {
		return nil, fmt.Errorf("{GetInventoryByID} invalid API response: %s", reply.Data)
	}

	hw, err := parseInventory(APIResult)
	if err != nil {
		return nil, fmt.Errorf("{GetInventoryByID} %s", err)
	}
	if hw != nil && hw.ID != 0 && hw.ID != id {
		return nil, fmt.Errorf("{GetInventoryByID} mismatched ID: requested %d, got %d", id, hw.ID)
	}
	return hw, nil
}

func (c *InventoryClient) GetHwInstallAgent(id int) (*string, error) {
	address := c.client.URL.String() + v2address.InventoryBase + "/" + strconv.Itoa(id) + "/curl"
	APIResult, err := c.client.Get(address)
	if err != nil {
		return nil, fmt.Errorf("{GetHwInstallAgent} %s", err)
	}
	var dataString *string
	err = http.Decode(APIResult.Data, &dataString)
	if err != nil {
		return nil, fmt.Errorf("{GetHwInstallAgent} %s", err)
	}
	return dataString, nil
}

func (c *InventoryClient) Delete(kind string, id int) (reply http.HTTPReply, err error) {
	if !(kind == "switch" || kind == "controller" || kind == "softgate" || kind == "equinix_metal_server" || kind == "phoenixnap_bmc_server" || kind == "server") {
		return reply, fmt.Errorf("Invalid hardware type. Available values : switch, controller, softgate, equinix_metal_server, phoenixnap_bmc_server, server")
	}

	address := c.client.URL.String() + v2address.InventoryBase + "/" + kind + "/" + strconv.Itoa(id)
	reply, err = c.client.Delete(address, nil)
	if err != nil {
		return reply, err
	}

	return reply, nil
}

func (c *InventoryClient) DeleteByName(kind, name string) (reply http.HTTPReply, err error) {
	if !(kind == "switch" || kind == "controller" || kind == "softgate" || kind == "equinix_metal_server") {
		return reply, fmt.Errorf("Invalid hardware type. Available values : switch, controller, softgate, equinix_metal_server")
	}

	address := c.client.URL.String() + v2address.InventoryBase + "/" + kind + "/" + name
	reply, err = c.client.Delete(address, nil)
	if err != nil {
		return reply, err
	}

	return reply, nil
}

func (c *InventoryClient) GetUsedIPs() ([]*UsedIP, error) {
	address := c.client.URL.String() + v2address.InventoryUsedIPs
	APIResult, err := c.client.Get(address)
	if err != nil {
		return nil, fmt.Errorf("{GetUsedIPs} %s", err)
	}

	var items []*UsedIP
	err = http.Decode(APIResult.Data, &items)
	if err != nil {
		return items, fmt.Errorf("{GetUsedIPs} %s", err)
	}
	return items, nil
}

func (c *InventoryClient) GetProfiles() ([]*Profile, error) {
	address := c.client.URL.String() + v2address.InventoryProfiles
	APIResult, err := c.client.Get(address)
	if err != nil {
		return nil, fmt.Errorf("{GetProfiles} %s", err)
	}

	var items []*Profile
	err = http.Decode(APIResult.Data, &items)
	if err != nil {
		return items, fmt.Errorf("{GetProfiles} %s", err)
	}
	return items, nil
}

func (c *InventoryClient) GetSubnets(siteID int) ([]*HWSubnet, error) {
	if !(siteID > 0) {
		return nil, fmt.Errorf("Specify site ID")
	}
	address := c.client.URL.String() + v2address.InventorySubnets + "?siteID=" + strconv.Itoa(siteID)
	APIResult, err := c.client.Get(address)
	if err != nil {
		return nil, fmt.Errorf("{GetInventorySubnets} %s", err)
	}

	var items []*HWSubnet
	err = http.Decode(APIResult.Data, &items)
	if err != nil {
		return items, fmt.Errorf("{GetInventorySubnets} %s", err)
	}
	return items, nil
}

func (c *InventoryClient) GetNOS() ([]*NOS, error) {
	address := c.client.URL.String() + v2address.InventoryNOS
	APIResult, err := c.client.Get(address)
	if err != nil {
		return nil, fmt.Errorf("{GetNOS} %s", err)
	}

	var items []*NOS
	err = http.Decode(APIResult.Data, &items)
	if err != nil {
		return items, fmt.Errorf("{GetNOS} %s", err)
	}
	return items, nil
}
