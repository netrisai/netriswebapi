package acl

import (
	"encoding/json"
	"testing"
)

func TestACLwICMPType(t *testing.T) {
	echoReply := 0
	for name, tt := range map[string]struct {
		icmpType *int
		want     interface{}
		sent     bool
	}{
		"icmp all":   {nil, nil, false},
		"echo reply": {&echoReply, float64(0), true},
	} {
		t.Run(name, func(t *testing.T) {
			js, err := json.Marshal(ACLw{ICMPType: tt.icmpType})
			if err != nil {
				t.Fatal(err)
			}
			var body map[string]interface{}
			if err := json.Unmarshal(js, &body); err != nil {
				t.Fatal(err)
			}
			got, sent := body["icmp_type"]
			if sent != tt.sent || got != tt.want {
				t.Fatalf("icmp_type = %v (sent %v), want %v (sent %v)", got, sent, tt.want, tt.sent)
			}
		})
	}
}
