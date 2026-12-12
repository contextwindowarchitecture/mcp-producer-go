I found one pod and one Service in cwa-poc.

**Pods**
- `openshift-mcp-server-5f6bbf9b85-shfz4` is Running and Ready (1/1), with 0 restarts. It is 13 minutes old and runs on node worker02.

**openshift-mcp-server pod details**
- **Image:** `quay.io/containers/kubernetes_mcp_server@sha256:2435ffc744a763df4df29369b222ff4dac98a23ac10493ecf464b7ececd483e0`
- **Service account:** `openshift-mcp-server`
- **Container port:** 8080/TCP, named `mcp`

**Services**
- `openshift-mcp-server` is a ClusterIP Service at 172.30.165.97, port 8080/TCP. Its selector is `mcp-server=openshift-mcp-server`, which matches the pod above.
