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

package http

import (
	"encoding/json"
	"fmt"
	"sort"
)

type BulkResult struct {
	Index      int                    `json:"index"`
	ID         int                    `json:"id"`
	Skipped    bool                   `json:"skipped"`
	StatusCode int                    `json:"statusCode"`
	Errors     map[string]interface{} `json:"errors"`
}

func (r BulkResult) Failed() bool {
	return len(r.Errors) > 0
}

func (r BulkResult) Error() string {
	keys := make([]string, 0, len(r.Errors))
	for k := range r.Errors {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	msg := ""
	for _, k := range keys {
		if msg != "" {
			msg += "; "
		}
		if k == "error" {
			msg += fmt.Sprint(r.Errors[k])
		} else {
			msg += k + ": " + fmt.Sprint(r.Errors[k])
		}
	}
	return msg
}

type BulkMeta struct {
	StatusCode int  `json:"statusCode"`
	Atomic     bool `json:"atomic"`
	RolledBack bool `json:"rolledBack"`
	Succeeded  int  `json:"succeeded"`
	Failed     int  `json:"failed"`
	Skipped    int  `json:"skipped"`
}

type BulkReply struct {
	StatusCode int
	Message    string
	Results    []BulkResult
	Meta       BulkMeta
	Raw        []byte
}

type bulkResponse struct {
	Data    json.RawMessage `json:"data"`
	Message string          `json:"message"`
	Meta    BulkMeta        `json:"meta"`
}

func (cred *HTTPCred) Bulk(method, address string, body interface{}) (*BulkReply, error) {
	js, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("{Bulk} %s", err)
	}
	reply, err := cred.customBodyRequest(method, address, js, cred.RedirectCount, "")
	if err != nil {
		return nil, err
	}
	out := &BulkReply{StatusCode: reply.StatusCode, Raw: reply.Data}
	var parsed bulkResponse
	if err := json.Unmarshal(reply.Data, &parsed); err != nil {
		out.Message = string(reply.Data)
		return out, nil
	}
	out.Message = parsed.Message
	out.Meta = parsed.Meta
	if len(parsed.Data) > 0 && parsed.Data[0] == '[' {
		var results []BulkResult
		if err := json.Unmarshal(parsed.Data, &results); err == nil {
			out.Results = results
		}
	}
	return out, nil
}
