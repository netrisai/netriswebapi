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

package acl

import (
	"encoding/json"
	"testing"
)

func TestACLwICMPTypeJSON(t *testing.T) {
	t.Run("nil omits icmp_type for ICMP ALL", func(t *testing.T) {
		b, err := json.Marshal(&ACLw{Name: "icmp-all", Proto: "icmp"})
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		var m map[string]interface{}
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		if _, exists := m["icmp_type"]; exists {
			t.Fatalf("expected icmp_type to be omitted, got %s", string(b))
		}
	})

	t.Run("zero encodes icmp_type 0 for Echo Reply", func(t *testing.T) {
		b, err := json.Marshal(&ACLw{Name: "icmp-echo-reply", Proto: "icmp", ICMPType: 0})
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		var m map[string]interface{}
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		v, exists := m["icmp_type"]
		if !exists || v != float64(0) {
			t.Fatalf("expected icmp_type=0, got %s", string(b))
		}
	})

	t.Run("non-zero encodes explicit icmp_type", func(t *testing.T) {
		b, err := json.Marshal(&ACLw{Name: "icmp-echo", Proto: "icmp", ICMPType: 8})
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		var m map[string]interface{}
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		v, exists := m["icmp_type"]
		if !exists || v != float64(8) {
			t.Fatalf("expected icmp_type=8, got %s", string(b))
		}
	})

	t.Run("icmpv6 type encodes explicit icmp_type", func(t *testing.T) {
		b, err := json.Marshal(&ACLw{Name: "icmpv6-echo", Proto: "icmpv6", ICMPType: 128})
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		var m map[string]interface{}
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		v, exists := m["icmp_type"]
		if !exists || v != float64(128) {
			t.Fatalf("expected icmp_type=128, got %s", string(b))
		}
	})
}
