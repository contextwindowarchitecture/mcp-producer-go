The pods in the namespace `cwa-poc` are as follows:

1. **cwa-agent-1-build** - Status: Completed
2. **cwa-agent-2-build** - Status: Completed
3. **cwa-agent-3-build** - Status: Completed
4. **cwa-agent-7549cf59cb-9qddk** - Status: Running
5. **openshift-mcp-server-5f6bbf9b85-shfz4** - Status: Running

For the pod **openshift-mcp-server-5f6bbf9b85-shfz4**:
- Full image reference: `quay.io/containers/kubernetes_mcp_server@sha256:2435ffc744a763df4df29369b222ff4dac98a23ac10493ecf464b7ececd483e0`
- Service account: `openshift-mcp-server`
- Container port: `8080/TCP`

The Service in the namespace `cwa-poc` is:
- **openshift-mcp-server** (Type: ClusterIP, Port: 8080/TCP)
