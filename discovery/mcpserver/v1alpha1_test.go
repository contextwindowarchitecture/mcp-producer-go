package mcpserver

import (
	"context"
	"testing"

	mcpv1alpha1 "github.com/kubernetes-sigs/mcp-lifecycle-operator/api/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

// alpha is an MCPServer as the OpenShift AI 3.5 operator build reports it:
// v1alpha1, one Ready condition, address.url and no verifiedEndpointURL.
func alpha(ns, name string, ready metav1.ConditionStatus, reason string) *mcpv1alpha1.MCPServer {
	stateless := true
	return &mcpv1alpha1.MCPServer{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name, Generation: 1, Labels: map[string]string{DefaultLabel: "true"}},
		Spec:       mcpv1alpha1.MCPServerSpec{MCP: mcpv1alpha1.MCPConfig{Stateless: &stateless}},
		Status: mcpv1alpha1.MCPServerStatus{
			ObservedGeneration: 1,
			Conditions: []metav1.Condition{
				{Type: "Accepted", Status: metav1.ConditionTrue, Reason: "Valid"},
				{Type: "Ready", Status: ready, Reason: reason},
			},
			Address: &mcpv1alpha1.MCPServerAddress{URL: "http://" + name + "." + ns + ".svc.cluster.local:8080/mcp"},
		},
	}
}

func TestFromV1alpha1(t *testing.T) {
	converted, err := FromV1alpha1(alpha("cwa-poc", "openshift-mcp-server", metav1.ConditionTrue, "Available"))
	if err != nil {
		t.Fatal(err)
	}
	s, ok, reason := Ready(converted, Options{})
	if !ok || reason != "" {
		t.Fatalf("ready: %v %s", ok, reason)
	}
	if s.ProducerID != "cwa-poc/openshift-mcp-server" || s.Endpoint != "http://openshift-mcp-server.cwa-poc.svc.cluster.local:8080/mcp" || !s.Stateless || s.Generation != 1 {
		t.Errorf("%+v", s)
	}

	cases := map[string]*mcpv1alpha1.MCPServer{
		"Verified_False":    alpha("cwa-poc", "a", metav1.ConditionFalse, "MCPEndpointUnavailable"),
		"Available_False":   alpha("cwa-poc", "a", metav1.ConditionFalse, "DeploymentUnavailable"),
		"Available_Unknown": alpha("cwa-poc", "a", metav1.ConditionUnknown, "Initializing"),
	}
	for want, in := range cases {
		converted, err := FromV1alpha1(in)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok, reason := Ready(converted, Options{}); ok || reason != want {
			t.Errorf("%s: ok %v reason %q", want, ok, reason)
		}
	}

	noAddress := alpha("cwa-poc", "a", metav1.ConditionTrue, "Available")
	noAddress.Status.Address = nil
	converted, _ = FromV1alpha1(noAddress)
	if _, ok, reason := Ready(converted, Options{}); ok || reason != "no_verified_endpoint" {
		t.Errorf("no address: ok %v reason %q", ok, reason)
	}
}

func alphaScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := mcpv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	return scheme
}

// A cluster that serves only v1alpha1: List falls back to it.
func TestListV1alpha1(t *testing.T) {
	c := fake.NewClientBuilder().WithScheme(alphaScheme(t)).
		WithObjects(alpha("cwa-poc", "openshift-mcp-server", metav1.ConditionTrue, "Available"),
			alpha("cwa-poc", "pending", metav1.ConditionFalse, "DeploymentUnavailable")).Build()
	servers, err := List(context.Background(), c, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(servers) != 1 || servers[0].ProducerID != "cwa-poc/openshift-mcp-server" || servers[0].APIVersion != VersionV1alpha1 {
		t.Errorf("%+v", servers)
	}
}

func TestReconcilerV1alpha1(t *testing.T) {
	ctx := context.Background()
	obj := alpha("cwa-poc", "openshift-mcp-server", metav1.ConditionTrue, "Available")
	c := fake.NewClientBuilder().WithScheme(alphaScheme(t)).WithObjects(obj).Build()
	var events []Event
	r := &Reconciler{Client: c, Version: VersionV1alpha1, Handler: func(e Event) { events = append(events, e) }}
	key := types.NamespacedName{Namespace: "cwa-poc", Name: "openshift-mcp-server"}
	if _, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: key}); err != nil {
		t.Fatal(err)
	}
	var m mcpv1alpha1.MCPServer
	if err := c.Get(ctx, key, &m); err != nil {
		t.Fatal(err)
	}
	m.Status.Conditions[1] = metav1.Condition{Type: "Ready", Status: metav1.ConditionFalse, Reason: "MCPEndpointUnavailable"}
	if err := c.Update(ctx, &m); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: key}); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0].Type != Added || events[0].Server.APIVersion != VersionV1alpha1 || events[1].Type != Removed || events[1].Reason != "Verified_False" {
		t.Errorf("%+v", events)
	}
}
