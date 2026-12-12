# Open Data Hub

How the producer reaches `openshift-mcp-server` when the MCP lifecycle operator deploys it on Open Data Hub (ODH) or OpenShift AI: the manifest, the discovery package, what the host owns on that path, and what the run on a cluster found. The facts about the operator come from `kubernetes-sigs/mcp-lifecycle-operator` at `v0.4.1-0.20261208134318-9398f008d43b`, the ODH clone at `9abcf5ed`, and the build OpenShift AI 3.5.6 ships, which serves `mcp.x-k8s.io/v1alpha1` only; those about the server from `openshift-mcp-server` at `40f8c6c3` and from `kubernetes-mcp-server` v0.2.0 running on that cluster (2026-12-12). The package is tested against a fake client and the manifest against the API types; the section The run records what the cluster showed.

## The operator path

```mermaid
flowchart LR
  M["MCPServer<br/>label mcp.opendatahub.io/cwa-producer: true"] --> O["mcp-lifecycle-operator<br/>Deployment · Service · NetworkPolicy<br/>initialize handshake"]
  O -->|"status: Accepted, Available, Verified, verifiedEndpointURL<br/>v1alpha1: Accepted, Ready, address.url"| M
  M --> D["discovery/mcpserver<br/>Ready · List · Reconciler"]
  D -->|"Server{ProducerID, Endpoint, TLS, Stateless}"| H["Host (agent pod)<br/>mcp.Client + gosdk.Attach<br/>caller's bearer token"]
  H -->|"tools/list · tools/call"| S["openshift-mcp-server<br/>require_oauth · passthrough"]
  S -->|"caller's token"| K["API server"]
```

| Step | Who | What |
| :-- | :-- | :-- |
| Deploy | Cluster admin | `deploy/odh/openshift-mcp-server.yaml`: ConfigMap with `config.toml`, ServiceAccount, `MCPServer` with the opt-in label, the image pinned by digest, `stateless: true`. The file is `mcp.x-k8s.io/v1`; a cluster that serves only `v1alpha1` rejects it with `no matches for kind`, and `sed 's#^apiVersion: mcp.x-k8s.io/v1$#apiVersion: mcp.x-k8s.io/v1alpha1#'` makes the copy to apply, since the fields the manifest uses exist in both |
| Verify | Operator | Reconciles the workload, runs an MCP `initialize` against the Service, sets `Accepted`, `Available`, `Verified` and `status.verifiedEndpointURL`; the `v1alpha1` build sets `Accepted` and `Ready` and `status.address.url`. A `401` from a `require_oauth` server counts as reachable in both: the condition is `True` and `status.serverInfo` stays empty, since the handshake carried no token |
| Discover | `discovery/mcpserver` | Admits an `MCPServer` with the label whose three conditions are `True` for the current generation and whose verified endpoint is set. Under `v1alpha1` the object is converted first (below) |
| Connect | Host | One `mcp.Client` per `Server`, `gosdk.Attach` with `ProducerID` from the `Server`, the caller's token on every request |
| Freeze | Host | `binding.Batch()` under `producer: { id: <ProducerID>, kind: "mcp" }`, as `docs/hosting.md` describes |

## The manifest

`deploy/odh/openshift-mcp-server.yaml` follows the operator's `examples/kubernetes-mcp-server/mcpserver-with-rbac.yaml`. The differences:

| Setting | Value | Reason |
| :-- | :-- | :-- |
| Image | `quay.io/containers/kubernetes_mcp_server@sha256:2435ffc7...` (v0.2.0) | The upstream release the server repository merges from, public, pinned by digest; the same `core` and `config` toolsets and the same config keys. The downstream `quay.io/redhat-user-workloads/crt-nshift-lightspeed-tenant/openshift-mcp-server` is not readable anonymously and would need a pull secret in the namespace and a digest taken after `skopeo login quay.io`. OpenShift AI 3.5.6 ships the two operators as related images and no server image |
| `read_only = true`, `toolsets = ["core", "config"]` | OpenShift defaults | The server registers read-only tools only; `tools/list` already reflects it |
| `stateless = true` and `spec.mcp.stateless: true` | Both | No sessions and no `list_changed`; the host relists tools per session (`docs/hosting.md`, Stateless servers) |
| `require_oauth = true`, `skip_jwt_verification = true`, `cluster_auth_mode = "passthrough"` | Per-caller identity | Every request must carry a bearer token and the server forwards it unchanged; OpenShift OAuth tokens are opaque, so there is nothing to verify locally. With an OIDC provider, `authorization_url` replaces `skip_jwt_verification` |
| ServiceAccount without a cluster role | Least privilege | With `require_oauth` no call reaches the API server under the pod identity |
| `network.ingressFrom` | Not set | The operator writes a NetworkPolicy either way. With `ingressFrom` set, only the listed peers may reach the port, under either posture. Without it, the open posture (the operator's default; the OpenShift AI 3.5.6 module operator passes no `--network-policy-default-posture`, and its restricted overlay is an e2e configuration) admits any source on the server port, and the restricted posture admits the operator's own pod. A restricted-posture cluster adds the agent pod here and must list the operator pod too, in `redhat-ods-applications` on OpenShift AI or `opendatahub` on ODH, or `Verified` never becomes `True`. `v1alpha1` has no `network` section |

The manifest is held to the API types by `TestManifest` in `discovery/mcpserver`: every field must exist, and the object must pass the gate once a verified status is attached.

## The discovery package

`discovery/mcpserver` has its own `go.mod` (`go 1.27`, as the operator module requires) so that a host outside Kubernetes never pulls controller-runtime. It depends on the operator's `api/v1` and `api/v1alpha1` types and on controller-runtime `v0.25.3`.

Two API versions. `List` lists `v1` and, when the API server does not serve it, `v1alpha1`; `Reconciler` watches the version the manager's REST mapper reports, or the one set in `Version`. A `v1alpha1` object goes through `FromV1alpha1`: the operator module's own conversion, which maps the single `Ready` condition to `Available` and `Verified` (`Ready=True/Available` gives both `True`; a handshake failure gives `Available=True`, `Verified=False`; any other `Ready` gives `Available` that status and `Verified=Unknown`), and then `status.address.url` as the endpoint, since `v1alpha1` has no `verifiedEndpointURL` and no gateway binding to replace the address. `Server.APIVersion` says which version the object was read as. The client's scheme must register the version the cluster serves; `cmd/list` registers both and prints what `List` returns:

```sh
cd discovery/mcpserver && go run ./cmd/list -namespace cwa-poc
```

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
- Sets `scope.tenant`, because the snapshot schema requires it (`minLength: 1`) and the assembler refuses a snapshot without it, as the first cluster run showed (`docs/hosting.md`, finding 14). ODH has no tenant; the Data Science Project namespace is the nearest thing (mapping.md, open question 2), and the example agent takes the `MCPServer`'s namespace unless `-tenant` names another, in `Context.Scope` and the snapshot scope alike.
- Lists tools once per session, since the server is stateless. `tools/list` already reflects `read_only`; the capability policy decides on top of it, per route and user.

Under a pod service account instead, with `require_oauth = false`, every call runs as that account: drop `required_scope: ["user"]` from the route and leave `scope.user` unset.

## Probing a deployed server

From a pod in the namespace (`deploy/odh/agent.yaml` runs `cwa-run`, which does this as the pod's service account), or through a port-forward to the Service:

```sh
oc whoami -t > /tmp/token
go run ./cmd/mcp-producer probe -url http://openshift-mcp-server.cwa-poc.svc.cluster.local:8080/mcp -token-file /tmp/token tools
go run ./cmd/mcp-producer probe -url ... -token-file /tmp/token -batch -producer cwa-poc/openshift-mcp-server call pods_list '{"namespace":"cwa-poc"}'
go run ./cmd/mcp-producer probe -url ... -token-file /tmp/token -record conformance/cases/<id>/input.json -id c1 call resources_get '{"apiVersion":"v1","kind":"Pod","namespace":"cwa-poc","name":"api-7f9c"}'
```

`-ca-file` adds the CA when `spec.transport.tls` is enabled. The recordings replaced the test server's imitations in the four cases shaped like this server's results (`docs/fixtures.md`, Recording), and `examples/agent/runs/2026-12-12/cluster/` keeps the server's `tools/list`, one batch built from a real result and the discovery listing.

## Cleaning up

`deploy/odh/cleanup.sh` deletes the agent's Deployment, BuildConfig, ImageStream, Role, RoleBinding, ServiceAccount and optional Secret, then the `MCPServer`, its ConfigMap and ServiceAccount, and waits for the operator to remove the server's Deployment. It deletes by kind and name because `oc delete -f` on the `v1` manifest fails where only `v1alpha1` is served. `--namespace` deletes the namespace instead.

## The run

On 2026-12-12, against OpenShift 4.22.22 with OpenShift AI 3.5.6, `DataScienceCluster` component `mcplifecycleoperator: Managed`, logged in as a cluster admin:

| Step | Result |
| :-- | :-- |
| `oc apply` of the `v1` manifest | `no matches for kind "MCPServer" in version "mcp.x-k8s.io/v1"`: the CRD serves `v1alpha1` only, with `status.address`, `conditions`, `serverInfo`, `deploymentName`, `serviceName`, `handshakeRetryCount` and no `network` in the spec. The operator history places that build between 2026-05-12 (`handshakeRetryCount`) and 2026-08-11 (`ingressFrom`) |
| `oc apply` of the `v1alpha1` copy | `Accepted=True/Valid`, then `Ready=True/Available` within 4 seconds, `address.url` `http://openshift-mcp-server.cwa-poc.svc.cluster.local:8080/mcp`; a Deployment, a Service and a NetworkPolicy. The operator log: `MCP endpoint returned auth error, treating as reachable`, `calling "initialize": sending "initialize": Unauthorized`; `serverInfo` stays `{}` |
| `cmd/list -namespace cwa-poc` | One `Server`: `cwa-poc/openshift-mcp-server`, the address above, `Stateless: true`, `APIVersion: v1alpha1` |
| Probe through `oc port-forward` with `oc whoami -t` | 14 tools listed, `_meta.io.modelcontextprotocol/serverInfo.name` `kubernetes-mcp-server` with an empty version; `pods_list_in_namespace`, `resources_get` and a paged listing recorded into the four cases |
| The agent, cluster profile | Two recorded runs, one with the Messages API and one with `qwen3-8b` served by vLLM on the same cluster (`docs/hosting.md`, The cluster runs) |
| `deploy/odh/agent.yaml`, image built by `start-build --from-dir` | The agent as a pod in `cwa-poc`. The first run failed at discovery: `List` asked the cluster scope, which the Role does not grant (`docs/hosting.md`, finding 16). After the fix, the pod discovered the server as `system:serviceaccount:cwa-poc:cwa-agent`, listed 14 tools through the producer, and ran `qwen3-8b` to a passing check in 23 seconds: `runs/2026-12-12/pod-openai`. The operator's open-posture NetworkPolicy admitted the pod |

What the run corrected in this document and in mapping.md: the module operator does not set the restricted posture; the manifest carries no `ingressFrom`; `scope.tenant` cannot be left unset; the image is the upstream release; OpenShift AI 3.5 serves `v1alpha1`, and the discovery package reads both versions.

## Open points

1. The label name. `mcp.opendatahub.io/cwa-producer` matches the group ODH uses on `MCPServer` objects; it is the package default and `Options.Label` overrides it until ODH's maintainers settle it (mapping.md, open question 1).
2. `scope.tenant`: the schema requires one and the platform has none. Whether the specification should let a route declare no tenant, or whether the namespace is the right value, is for the specification repository (open question 2).
3. The operator's `Verified` (and `v1alpha1` `Ready`) is `True` after a `401`, with an empty `serverInfo`. For a `require_oauth` server the condition proves reachability and HTTP speech only; a host that wants a verified handshake runs its own `initialize` with a token.
4. The restricted posture. The pod run went through the open posture's NetworkPolicy; a restricted-posture cluster, where the manifest must list the agent pod and the operator's namespace in `ingressFrom`, is not exercised.
