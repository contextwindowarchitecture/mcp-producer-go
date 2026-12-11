# Open Data Hub

How the producer reaches `openshift-mcp-server` when the MCP lifecycle operator deploys it on Open Data Hub (ODH): the manifest, the discovery package, and what the host owns on that path. The facts about the operator come from `kubernetes-sigs/mcp-lifecycle-operator` at `v0.4.1-0.20261208134318-9398f008d43b` and the ODH clone at `9abcf5ed`; those about the server from `openshift-mcp-server` at `40f8c6c3`. Nothing in this document has run against a cluster yet: the package is tested against a fake client and the manifest against the API types.

## The operator path

```mermaid
flowchart LR
  M["MCPServer<br/>label mcp.opendatahub.io/cwa-producer: true"] --> O["mcp-lifecycle-operator<br/>Deployment · Service · NetworkPolicy<br/>initialize handshake"]
  O -->|"status: Accepted, Available, Verified<br/>verifiedEndpointURL"| M
  M --> D["discovery/mcpserver<br/>Ready · List · Reconciler"]
  D -->|"Server{ProducerID, Endpoint, TLS, Stateless}"| H["Host (agent pod)<br/>mcp.Client + gosdk.Attach<br/>caller's bearer token"]
  H -->|"tools/list · tools/call"| S["openshift-mcp-server<br/>require_oauth · passthrough"]
  S -->|"caller's token"| K["API server"]
```

| Step | Who | What |
| :-- | :-- | :-- |
| Deploy | Cluster admin | `deploy/odh/openshift-mcp-server.yaml`: ConfigMap with `config.toml`, ServiceAccount, `MCPServer` with the opt-in label, the image pinned by digest, `stateless: true`, `ingressFrom` for the operator and the agent |
| Verify | Operator | Reconciles the workload, runs an MCP `initialize` against the Service, sets `Accepted`, `Available`, `Verified` and `status.verifiedEndpointURL` |
| Discover | `discovery/mcpserver` | Admits an `MCPServer` with the label whose three conditions are `True` for the current generation and whose verified endpoint is set |
| Connect | Host | One `mcp.Client` per `Server`, `gosdk.Attach` with `ProducerID` from the `Server`, the caller's token on every request |
| Freeze | Host | `binding.Batch()` under `producer: { id: <ProducerID>, kind: "mcp" }`, as `docs/hosting.md` describes |

## The manifest

`deploy/odh/openshift-mcp-server.yaml` follows the operator's `examples/kubernetes-mcp-server/mcpserver-with-rbac.yaml`. The differences:

| Setting | Value | Reason |
| :-- | :-- | :-- |
| Image | `quay.io/redhat-user-workloads/crt-nshift-lightspeed-tenant/openshift-mcp-server@sha256:<digest>` | The downstream image; the tag `latest` moves. The repository is not readable anonymously, so the digest is left for the deployer: `skopeo inspect --format '{{.Digest}}' docker://...:latest` after `skopeo login quay.io` |
| `read_only = true`, `toolsets = ["core", "config"]` | OpenShift defaults | The server registers read-only tools only; `tools/list` already reflects it |
| `stateless = true` and `spec.mcp.stateless: true` | Both | No sessions and no `list_changed`; the host relists tools per session (`docs/hosting.md`, Stateless servers) |
| `require_oauth = true`, `skip_jwt_verification = true`, `cluster_auth_mode = "passthrough"` | Per-caller identity | Every request must carry a bearer token and the server forwards it unchanged; OpenShift OAuth tokens are opaque, so there is nothing to verify locally. With an OIDC provider, `authorization_url` replaces `skip_jwt_verification` |
| ServiceAccount without a cluster role | Least privilege | With `require_oauth` no call reaches the API server under the pod identity |
| `network.ingressFrom` | Operator and agent pods | Under the module operator's restricted posture, setting the list replaces the automatic peers; the operator must stay listed or `Verified` never becomes `True` |

The manifest is held to the API types by `TestManifest` in `discovery/mcpserver`: every field must exist, and the object must pass the gate once a verified status is attached.

## The discovery package

`discovery/mcpserver` has its own `go.mod` (`go 1.27`, as the operator module requires) so that a host outside Kubernetes never pulls controller-runtime. It depends on the operator's `api/v1` types and on controller-runtime `v0.25.3`.

```go
import mcpdiscovery "github.com/contextwindowarchitecture/mcp-producer-go/discovery/mcpserver"

// Once, with any controller-runtime client.
servers, err := mcpdiscovery.List(ctx, c, mcpdiscovery.Options{Namespaces: []string{"cwa-poc"}})

// Or continuously, under a manager.
r := &mcpdiscovery.Reconciler{Options: mcpdiscovery.Options{}, Handler: func(e mcpdiscovery.Event) {
    switch e.Type {
    case mcpdiscovery.Added, mcpdiscovery.Updated:
        connect(e.Server) // a new mcp.Client with gosdk.Attach(client, producer.Context{ProducerID: e.Server.ProducerID, ...}, opts)
    case mcpdiscovery.Removed:
        disconnect(e.Server.Key) // e.Reason says why: Verified_False, stale_status, deleted, ...
    }
}}
err = r.SetupWithManager(mgr)
```

| Gate | Field | Reason when it fails |
| :-- | :-- | :-- |
| Opt-in | `metadata.labels["mcp.opendatahub.io/cwa-producer"] == "true"` (`Options.Label`) | `not_labelled` |
| Namespace | In `Options.Namespaces` when set | `namespace` |
| Status current | `status.observedGeneration == metadata.generation` | `stale_status` |
| Conditions | `Accepted`, `Available`, `Verified` all `True` | `<type>_<status>`, such as `Verified_False` |
| Endpoint | `status.verifiedEndpointURL` set | `no_verified_endpoint` |

What a `Server` carries, and what it never carries:

| Field | From | Rule |
| :-- | :-- | :-- |
| `ProducerID` | `<namespace>/<name>` (`Options.ProducerID` overrides) | The application's key in its route policy. Never `status.serverInfo.name` |
| `Endpoint` | `status.verifiedEndpointURL` | The in-cluster Service URL the handshake verified, path included. `status.address.url` is replaced by a gateway address when one is configured and is not used |
| `TLS` | `spec.transport.tls` | Whether to speak HTTPS and which CA bundle Secret to trust |
| `Stateless` | `spec.mcp.stateless` | The host relists tools per session |
| `ServerInfo` | `status.serverInfo` | Display and logging only; self-reported |

The operator's `Verified` condition records that its own pod completed an MCP `initialize` against the Service. It is a discovery gate, stricter than `Available`. CWA's `verified: true` on the route's producer entry is the application's decision that the server's output may go unmarked (R-10, R-15); the package does not write route policies and the host must not copy the condition into one.

`Reconciler` reports a change only when what a host connects with changed: endpoint, producer id, TLS, statelessness or generation. A change to `status.serverInfo` alone produces no event.

## Identity on the passthrough path

With `cluster_auth_mode = "passthrough"` the server forwards the caller's bearer token to the API server, so the cluster authorizes each tool call as the caller. The host therefore:

- Sends the caller's token on every request to the server, through the `HTTPClient` of `mcp.StreamableClientTransport`. The probe does the same with `-token-file`.
- Sets `scope.user` in `producer.Context.Scope` to the caller it authenticated, the same identity whose token it forwards. The route's `required_scope: ["user"]` on `evidence.tool_results` then holds.
- Leaves `scope.tenant` unset. ODH has no tenant; the Data Science Project namespace is the nearest thing (mapping.md, open question 2). A host that chooses the namespace sets it in `Context.Scope` and the snapshot scope alike; the route policy decides whether any slot requires it.
- Lists tools once per session, since the server is stateless. `tools/list` already reflects `read_only`; the capability policy decides on top of it, per route and user.

Under a pod service account instead, with `require_oauth = false`, every call runs as that account: drop `required_scope: ["user"]` from the route and leave `scope.user` unset.

## Probing a deployed server

From a pod in the agent namespace, or through a port-forward to the Service:

```sh
oc whoami -t > /tmp/token
go run ./cmd/mcp-producer probe -url http://openshift-mcp-server.cwa-poc.svc.cluster.local:8080/mcp -token-file /tmp/token tools
go run ./cmd/mcp-producer probe -url ... -token-file /tmp/token -batch -producer cwa-poc/openshift-mcp-server call pods_list '{"namespace":"cwa-poc"}'
go run ./cmd/mcp-producer probe -url ... -token-file /tmp/token -record conformance/cases/<id>/input.json -id c1 call resources_get '{"apiVersion":"v1","kind":"Pod","namespace":"cwa-poc","name":"api-7f9c"}'
```

`-ca-file` adds the CA when `spec.transport.tls` is enabled. The recordings replace the test server's imitations in the four cases shaped like this server's results (`docs/fixtures.md`, Recording).

## Open points

1. The label name. `mcp.opendatahub.io/cwa-producer` matches the group ODH uses on `MCPServer` objects; it is the package default and `Options.Label` overrides it until ODH's maintainers settle it (mapping.md, open question 1).
2. `scope.tenant`, above (open question 2).
3. The image digest, which a deployer with access to the repository records in the manifest.
4. A run against a cluster: none has happened. `discovery/mcpserver` is tested against controller-runtime's fake client and the manifest against the API types.
