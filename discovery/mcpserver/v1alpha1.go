package mcpserver

import (
	"fmt"

	mcpv1 "github.com/kubernetes-sigs/mcp-lifecycle-operator/api/v1"
	mcpv1alpha1 "github.com/kubernetes-sigs/mcp-lifecycle-operator/api/v1alpha1"
)

// The API versions a cluster may serve MCPServer under. OpenShift AI 3.5
// ships an operator build that serves v1alpha1 only; the operator this
// module tracks stores v1.
const (
	VersionV1       = "v1"
	VersionV1alpha1 = "v1alpha1"
)

// FromV1alpha1 converts an MCPServer served as mcp.x-k8s.io/v1alpha1 to the
// v1 type Ready reads, through the operator module's own conversion. That
// conversion maps the single v1alpha1 Ready condition to Available and
// Verified: Ready=True/Available gives both True; a handshake failure
// (reason MCPEndpointUnavailable) gives Available=True and Verified=False;
// any other Ready status gives Available that status and Verified=Unknown.
// v1alpha1 has no verifiedEndpointURL and no gateway binding, so
// status.address.url, the Service URL the operator's handshake used, becomes
// the endpoint.
func FromV1alpha1(in *mcpv1alpha1.MCPServer) (*mcpv1.MCPServer, error) {
	out := &mcpv1.MCPServer{}
	if err := in.ConvertTo(out); err != nil {
		return nil, fmt.Errorf("mcpserver: convert v1alpha1: %w", err)
	}
	if out.Status.VerifiedEndpointURL == "" && in.Status.Address != nil {
		out.Status.VerifiedEndpointURL = in.Status.Address.URL
	}
	return out, nil
}
