// Package mcpserver discovers the MCP servers an application may connect to
// from the MCPServer objects (mcp.x-k8s.io/v1) that the MCP lifecycle
// operator manages, as Open Data Hub deploys them.
//
// An MCPServer is a candidate when it carries the opt-in label, and ready
// when the operator reports Accepted, Available and Verified as True for the
// current generation and has recorded the verified endpoint URL. Ready
// returns what a host needs to connect: the endpoint, the TLS settings and
// whether the server is stateless, under a producer id built from the
// object's namespace and name. The self-reported status.serverInfo is passed
// through for display and is never used for identity.
//
// The operator's Verified condition records that its own pod completed an
// MCP initialize handshake against the Service. It is a discovery gate here
// and nothing else: CWA's verified: true on a route's producer entry is the
// application's decision and is not derived from it.
//
// List reads the ready servers once. Reconciler watches them through a
// controller-runtime manager and reports each change to a handler. The
// package has its own go.mod so that a host outside Kubernetes never pulls
// controller-runtime.
package mcpserver
