package mcpserver

import (
	"context"
	"errors"
	"testing"

	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

// namespacedOnly refuses a List at cluster scope, as the API server does for
// a service account whose rights come from a Role.
type namespacedOnly struct{ client.Reader }

var errForbidden = errors.New("forbidden at the cluster scope")

func (n namespacedOnly) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	var o client.ListOptions
	o.ApplyOptions(opts)
	if o.Namespace == "" {
		return errForbidden
	}
	return n.Reader.List(ctx, list, opts...)
}

// TestListNamespaced: with Namespaces set, List never asks for the cluster,
// so a Role in the namespace is enough; without it, the refusal surfaces.
func TestListNamespaced(t *testing.T) {
	c := namespacedOnly{fake.NewClientBuilder().WithScheme(newScheme(t)).
		WithObjects(ready("team-a", "k8s"), ready("team-b", "docs")).Build()}
	servers, err := List(context.Background(), c, Options{Namespaces: []string{"team-a"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(servers) != 1 || servers[0].ProducerID != "team-a/k8s" {
		t.Fatalf("got %+v, want team-a/k8s", servers)
	}
	if _, err := List(context.Background(), c, Options{}); !errors.Is(err, errForbidden) {
		t.Fatalf("cluster-scope list: got %v, want the refusal", err)
	}
}
