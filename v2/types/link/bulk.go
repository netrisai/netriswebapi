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

package link

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/netrisai/netriswebapi/http"
	v2address "github.com/netrisai/netriswebapi/http/addresses/v2"
)

type LinkBulkUpdate struct {
	ID       int          `json:"id"`
	Local    *LinkIDNameU `json:"local,omitempty"`
	Remote   *LinkIDNameU `json:"remote,omitempty"`
	Underlay string       `json:"underlay,omitempty"`
}

func (c *Client) AddBulk(links []*Linkw, atomic bool) (*http.BulkReply, error) {
	body := struct {
		Links  []*Linkw `json:"links"`
		Atomic bool     `json:"atomic"`
	}{links, atomic}
	return c.client.Bulk("POST", c.client.URL.String()+v2address.LinksBulk, body)
}

func (c *Client) UpdateBulk(links []*LinkBulkUpdate, atomic bool) (*http.BulkReply, error) {
	body := struct {
		Links  []*LinkBulkUpdate `json:"links"`
		Atomic bool              `json:"atomic"`
	}{links, atomic}
	return c.client.Bulk("PUT", c.client.URL.String()+v2address.LinksBulk, body)
}

func (c *Client) DeleteBulk(ids []int, atomic bool) (*http.BulkReply, error) {
	body := struct {
		IDs    []int `json:"ids"`
		Atomic bool  `json:"atomic"`
	}{ids, atomic}
	return c.client.Bulk("DELETE", c.client.URL.String()+v2address.LinksBulk, body)
}

var ErrLookupUnsupported = errors.New("the Netris Controller does not support the link lookup API")

type LookupError struct {
	StatusCode int
	Body       string
}

func (e *LookupError) Error() string {
	return fmt.Sprintf("{LookupLinks} HTTP %d %s", e.StatusCode, e.Body)
}

func (c *Client) Lookup(ports []string, ids []int) ([]*Link, error) {
	body := struct {
		Ports []string `json:"ports,omitempty"`
		IDs   []int    `json:"ids,omitempty"`
	}{ports, ids}
	js, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("{LookupLinks} %s", err)
	}
	reply, err := c.client.PostRead(c.client.URL.String()+v2address.LinksLookup, js)
	if err != nil {
		return nil, fmt.Errorf("{LookupLinks} %s", err)
	}
	switch reply.StatusCode {
	case 200:
	case 404, 405:
		return nil, ErrLookupUnsupported
	default:
		return nil, &LookupError{StatusCode: reply.StatusCode, Body: string(reply.Data)}
	}
	result, err := http.ParseAPIResponse(reply.Data)
	if err != nil {
		return nil, fmt.Errorf("{LookupLinks} %s", err)
	}
	items, err := parse(result)
	if err != nil {
		return nil, fmt.Errorf("{LookupLinks} %s", err)
	}
	return items, nil
}
