# An opt-in label on MCPServer objects for context producers

For `kubernetes-sigs/mcp-lifecycle-operator`, as a discussion or an issue. Nothing in it asks for a change to the CRD or the controller.

## What we are doing

`contextwindowarchitecture/mcp-producer-go` is a library that turns the results an MCP client receives into Context Window Architecture (CWA) producer batches, so an application can assemble what a model sees from typed, traced items. Its optional `discovery/mcpserver` module finds the servers an application may connect to from the `MCPServer` objects this operator manages. It admits an object when:

- `metadata.labels` carries an opt-in label with value `"true"`;
- `status.observedGeneration` equals `metadata.generation`;
- the `Accepted`, `Available` and `Verified` conditions are `True`;
- `status.verifiedEndpointURL` is set, which it then uses as the endpoint, path included.

Where a cluster serves only `mcp.x-k8s.io/v1alpha1`, as the build in OpenShift AI 3.5.6 does, the module lists that version and converts it through this repository's own `ConvertTo` (`Ready` becomes `Available` and `Verified`), and takes `status.address.url` as the endpoint. The label check is the same in both versions.

It reads `spec.transport.tls` for how to speak to the Service and `spec.mcp.stateless` to know whether to relist tools per session. It uses `status.serverInfo` for display only: the producer's identity is the object's namespace and name, chosen by the application, never what the server reports about itself. The operator's `Verified` condition is a discovery gate; it is not copied into any trust decision the application makes about the server's output.

## What we ask

1. Confirmation that a label on the `MCPServer` object itself, outside the `mcp.x-k8s.io/` prefix, is supported: the operator preserves it and does not treat it as its own. `spec.extraLabels` reaches the Deployment, the pod template and the Service, which is not where a client-side discovery watches.
2. Whether the project wants a documented convention for third-party opt-in labels on `MCPServer`, for example a line in the API documentation that labels outside `mcp.x-k8s.io/` are the user's. If not, we keep our own default, `mcp.opendatahub.io/cwa-producer`, configurable per deployment.

## What we do not ask

- No field in the CRD. Opt-in and the application's own settings live in a label and a ConfigMap the application reads.
- No change to the handshake, the conditions or `status.verifiedEndpointURL`. They are what make client-side discovery possible without a second health check. One observation for context: against a server with `require_oauth`, the handshake gets `401` and the controller treats the endpoint as reachable, so `Verified` (or `Ready`) says the Service answers MCP over HTTP and nothing about an authenticated handshake; a host that needs one runs its own `initialize` with a token.

## Reference

- The module: `contextwindowarchitecture/mcp-producer-go`, `discovery/mcpserver` (`Ready`, `List`, `Reconciler`), tested against controller-runtime's fake client and run against an OpenShift AI 3.5.6 cluster (2026-12-12), pinned to `v0.4.1-0.20261208134318-9398f008d43b` of this repository, the first version with `status.verifiedEndpointURL`.
- The manifest it was written against: `deploy/odh/openshift-mcp-server.yaml` in the same repository, derived from `examples/kubernetes-mcp-server/mcpserver-with-rbac.yaml`.
- The specification: https://contextwindowarchitecture.io, `guides/mcp.md` in `contextwindowarchitecture/contextwindowarchitecture`.
