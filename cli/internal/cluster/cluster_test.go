package cluster

import "testing"

func TestNamesNodeImage(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config string
		want   bool
	}{
		{"none", "kind: Cluster\napiVersion: kind.x-k8s.io/v1alpha4\nnodes:\n  - role: control-plane\n", false},
		{"on its node", "kind: Cluster\nnodes:\n  - role: control-plane\n    image: kindest/node:v1.37.0@sha256:abc\n", true},
		{"first key of its node", "nodes:\n  - image: kindest/node:v1.37.0\n    role: control-plane\n", true},
		{"commented out", "nodes:\n  - role: control-plane\n    # image: kindest/node:v1.37.0\n", false},
		{"empty", "nodes:\n  - role: control-plane\n    image:\n", false},
		{"empty, before another key", "nodes:\n  - image:\n    role: control-plane\n", false},
		{"only in a comment after something else", "nodes:\n  - role: control-plane # image: kindest/node:v1.37.0\n", false},
	} {
		if got := namesNodeImage([]byte(tc.config)); got != tc.want {
			t.Errorf("%s: got %t, want %t", tc.name, got, tc.want)
		}
	}
}
