package mcpserver

import (
	"os"
	"strings"
	"testing"

	mcpv1 "github.com/kubernetes-sigs/mcp-lifecycle-operator/api/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/yaml"
)

// TestManifest holds deploy/odh/openshift-mcp-server.yaml to the MCPServer
// API: every field must exist in the type, and the object must pass the
// discovery gate once the operator has verified it.
func TestManifest(t *testing.T) {
	raw, err := os.ReadFile("../../deploy/odh/openshift-mcp-server.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var server *mcpv1.MCPServer
	kinds := []string{}
	for _, doc := range strings.Split(string(raw), "\n---") {
		var head struct {
			Kind     string `json:"kind"`
			Metadata struct {
				Name      string `json:"name"`
				Namespace string `json:"namespace"`
			} `json:"metadata"`
		}
		if err := yaml.Unmarshal([]byte(doc), &head); err != nil {
			t.Fatal(err)
		}
		if head.Kind == "" {
			continue
		}
		kinds = append(kinds, head.Kind)
		if head.Metadata.Namespace != "cwa-poc" {
			t.Errorf("%s %s in namespace %q", head.Kind, head.Metadata.Name, head.Metadata.Namespace)
		}
		if head.Kind == "MCPServer" {
			server = &mcpv1.MCPServer{}
			if err := yaml.UnmarshalStrict([]byte(doc), server); err != nil {
				t.Fatalf("MCPServer does not match the API: %v", err)
			}
		}
	}
	if strings.Join(kinds, " ") != "ConfigMap ServiceAccount MCPServer" {
		t.Errorf("kinds: %v", kinds)
	}
	if server == nil {
		t.Fatal("no MCPServer")
	}
	ref := server.Spec.Source.ContainerImage.Ref
	if !strings.HasPrefix(ref, "quay.io/containers/kubernetes_mcp_server@sha256:") || len(ref) != len("quay.io/containers/kubernetes_mcp_server@sha256:")+64 {
		t.Errorf("image is not pinned by digest: %s", ref)
	}
	if server.Spec.MCP.Stateless == nil || !*server.Spec.MCP.Stateless {
		t.Error("spec.mcp.stateless is not true")
	}
	// No ingressFrom: declaring it restricts ingress to the listed peers under
	// either posture, and the open posture admits any source without it.
	if server.Spec.Network != nil && len(server.Spec.Network.IngressFrom) > 0 {
		t.Errorf("ingressFrom is set: %v", server.Spec.Network.IngressFrom)
	}
	if len(server.Spec.Config.Arguments) != 2 || server.Spec.Config.Arguments[0] != "--config" {
		t.Errorf("arguments: %v", server.Spec.Config.Arguments)
	}
	if _, ok, reason := Ready(server, Options{}); ok || reason != "Accepted_Unknown" {
		t.Errorf("before verification: ok %v reason %s", ok, reason)
	}
	server.Status = mcpv1.MCPServerStatus{
		ObservedGeneration:  server.Generation,
		Conditions:          conditions(metav1.ConditionTrue, metav1.ConditionTrue, metav1.ConditionTrue),
		VerifiedEndpointURL: "http://openshift-mcp-server.cwa-poc.svc.cluster.local:8080/mcp",
	}
	s, ok, reason := Ready(server, Options{})
	if !ok || s.ProducerID != "cwa-poc/openshift-mcp-server" || !s.Stateless {
		t.Errorf("verified: ok %v reason %s %+v", ok, reason, s)
	}
}
