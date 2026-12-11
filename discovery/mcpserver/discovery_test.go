package mcpserver

import (
	"context"
	"testing"

	mcpv1 "github.com/kubernetes-sigs/mcp-lifecycle-operator/api/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

func conditions(accepted, available, verified metav1.ConditionStatus) []metav1.Condition {
	return []metav1.Condition{
		{Type: ConditionAccepted, Status: accepted},
		{Type: ConditionAvailable, Status: available},
		{Type: ConditionVerified, Status: verified},
	}
}

// ready is an MCPServer the operator has verified.
func ready(ns, name string) *mcpv1.MCPServer {
	stateless := true
	return &mcpv1.MCPServer{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name, Generation: 3, Labels: map[string]string{DefaultLabel: "true"}},
		Spec:       mcpv1.MCPServerSpec{MCP: mcpv1.MCPConfig{Stateless: &stateless}},
		Status: mcpv1.MCPServerStatus{
			ObservedGeneration:  3,
			Conditions:          conditions(metav1.ConditionTrue, metav1.ConditionTrue, metav1.ConditionTrue),
			VerifiedEndpointURL: "http://" + name + "." + ns + ".svc.cluster.local:8080/mcp",
			Address:             &mcpv1.MCPServerAddress{URL: "https://gateway.example/" + name},
			ServerInfo:          &mcpv1.MCPServerInfo{Name: "a-name-the-server-chose", Version: "9"},
		},
	}
}

func TestReady(t *testing.T) {
	base := ready("odh", "ocp")
	s, ok, reason := Ready(base, Options{})
	if !ok || reason != "" {
		t.Fatalf("ready: %v %s", ok, reason)
	}
	if s.ProducerID != "odh/ocp" || s.Endpoint != "http://ocp.odh.svc.cluster.local:8080/mcp" || !s.Stateless || s.TLS != nil || s.Generation != 3 {
		t.Errorf("%+v", s)
	}
	if s.ServerInfo == nil || s.ServerInfo.Name != "a-name-the-server-chose" {
		t.Errorf("serverInfo not passed through for display: %+v", s.ServerInfo)
	}
	if s, _, _ := Ready(base, Options{ProducerID: func(m *mcpv1.MCPServer) string { return "mcp-" + m.Name }}); s.ProducerID != "mcp-ocp" {
		t.Errorf("ProducerID option: %s", s.ProducerID)
	}

	cases := map[string]func(*mcpv1.MCPServer){
		"not_labelled":         func(m *mcpv1.MCPServer) { delete(m.Labels, DefaultLabel) },
		"namespace":            nil,
		"stale_status":         func(m *mcpv1.MCPServer) { m.Generation = 4 },
		"Verified_False":       func(m *mcpv1.MCPServer) { m.Status.Conditions[2].Status = metav1.ConditionFalse },
		"Available_Unknown":    func(m *mcpv1.MCPServer) { m.Status.Conditions = m.Status.Conditions[:1] },
		"Accepted_Unknown":     func(m *mcpv1.MCPServer) { m.Status.Conditions = nil },
		"no_verified_endpoint": func(m *mcpv1.MCPServer) { m.Status.VerifiedEndpointURL = " " },
	}
	for want, mutate := range cases {
		m := ready("odh", "ocp")
		opts := Options{}
		if mutate == nil {
			opts.Namespaces = []string{"elsewhere"}
		} else {
			mutate(m)
		}
		if _, ok, reason := Ready(m, opts); ok || reason != want {
			t.Errorf("%s: ok %v reason %q", want, ok, reason)
		}
	}

	// A custom label and TLS settings come through.
	m := ready("odh", "ocp")
	m.Labels = map[string]string{"example.com/producer": "true"}
	m.Spec.Transport = &mcpv1.TransportConfig{TLS: &mcpv1.TLSClientConfig{Enabled: true, CABundleSecret: &mcpv1.SecretReference{Name: "ca"}}}
	s, ok, _ = Ready(m, Options{Label: "example.com/producer"})
	if !ok || s.TLS == nil || !s.TLS.Enabled || s.TLS.CABundleSecret.Name != "ca" {
		t.Errorf("tls: ok %v %+v", ok, s.TLS)
	}
}

func newScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := mcpv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	return scheme
}

func TestList(t *testing.T) {
	unready := ready("odh", "pending")
	unready.Status.Conditions[2].Status = metav1.ConditionFalse
	unlabelled := ready("odh", "other")
	unlabelled.Labels = nil
	c := fake.NewClientBuilder().WithScheme(newScheme(t)).
		WithObjects(ready("odh", "ocp"), ready("team-b", "ocp"), unready, unlabelled).Build()
	servers, err := List(context.Background(), c, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(servers) != 2 || servers[0].ProducerID != "odh/ocp" || servers[1].ProducerID != "team-b/ocp" {
		t.Errorf("%+v", servers)
	}
	servers, err = List(context.Background(), c, Options{Namespaces: []string{"team-b"}})
	if err != nil || len(servers) != 1 || servers[0].Key.Namespace != "team-b" {
		t.Errorf("%v %+v", err, servers)
	}
}

func TestReconcilerEvents(t *testing.T) {
	ctx := context.Background()
	obj := ready("odh", "ocp")
	c := fake.NewClientBuilder().WithScheme(newScheme(t)).WithObjects(obj).Build()
	var events []Event
	r := &Reconciler{Client: c, Handler: func(e Event) { events = append(events, e) }}
	key := types.NamespacedName{Namespace: "odh", Name: "ocp"}
	reconcile := func() {
		t.Helper()
		if _, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: key}); err != nil {
			t.Fatal(err)
		}
	}
	update := func(mutate func(*mcpv1.MCPServer)) {
		t.Helper()
		var m mcpv1.MCPServer
		if err := c.Get(ctx, key, &m); err != nil {
			t.Fatal(err)
		}
		mutate(&m)
		if err := c.Update(ctx, &m); err != nil {
			t.Fatal(err)
		}
	}

	reconcile() // added
	reconcile() // nothing changed
	update(func(m *mcpv1.MCPServer) { m.Status.ServerInfo.Version = "10" })
	reconcile() // display-only change: no event
	update(func(m *mcpv1.MCPServer) { m.Status.VerifiedEndpointURL = "http://ocp.odh.svc.cluster.local:9090/mcp" })
	reconcile() // updated
	update(func(m *mcpv1.MCPServer) { m.Status.Conditions[2].Status = metav1.ConditionFalse })
	reconcile() // removed: Verified_False
	reconcile() // still not ready: no event
	update(func(m *mcpv1.MCPServer) { m.Status.Conditions[2].Status = metav1.ConditionTrue })
	reconcile() // added again
	if err := c.Delete(ctx, obj); err != nil {
		t.Fatal(err)
	}
	reconcile() // removed: deleted
	if len(r.Servers()) != 0 {
		t.Errorf("servers after delete: %+v", r.Servers())
	}

	want := []struct {
		typ    EventType
		reason string
	}{{Added, ""}, {Updated, ""}, {Removed, "Verified_False"}, {Added, ""}, {Removed, "deleted"}}
	if len(events) != len(want) {
		t.Fatalf("%d events: %+v", len(events), events)
	}
	for i, w := range want {
		if events[i].Type != w.typ || events[i].Reason != w.reason || events[i].Server.ProducerID != "odh/ocp" {
			t.Errorf("event %d: %+v, want %v %q", i, events[i], w.typ, w.reason)
		}
	}
	if events[1].Server.Endpoint != "http://ocp.odh.svc.cluster.local:9090/mcp" {
		t.Errorf("updated endpoint: %s", events[1].Server.Endpoint)
	}
	var _ client.Reader = c
}
