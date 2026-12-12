#!/bin/bash
# Removes from the cluster what deploy/odh/openshift-mcp-server.yaml,
# deploy/odh/agent.yaml and the README's build step created, so that the
# next person starts clean.
#
#   deploy/odh/cleanup.sh                # the objects; the namespace stays
#   deploy/odh/cleanup.sh --namespace    # the whole namespace
#   deploy/odh/cleanup.sh [--namespace] other-ns
#
# Objects are deleted by kind and name, not from the files: the server
# manifest is mcp.x-k8s.io/v1 and a cluster that serves only v1alpha1 cannot
# read it, while a delete by name works under either version. Deleting the
# MCPServer makes the operator remove its Deployment, Service and
# NetworkPolicy; deleting the BuildConfig removes its builds and their pods.
# The Secret for the Messages API is removed if it exists.
set -euo pipefail
whole=false
ns=cwa-poc
for arg in "$@"; do
  case $arg in
    --namespace) whole=true ;;
    -h|--help) sed -n '2,15p' "$0"; exit 0 ;;
    *) ns=$arg ;;
  esac
done

if $whole; then
  oc delete namespace "$ns" --ignore-not-found
  exit 0
fi

oc -n "$ns" delete --ignore-not-found \
  deployment/cwa-agent buildconfig/cwa-agent imagestream/cwa-agent \
  rolebinding/cwa-agent role/cwa-agent serviceaccount/cwa-agent \
  secret/cwa-agent-anthropic
oc -n "$ns" delete --ignore-not-found \
  mcpserver/openshift-mcp-server configmap/openshift-mcp-server-config serviceaccount/openshift-mcp-server
# The operator removes the server's workload asynchronously; wait for it.
oc -n "$ns" wait --for=delete deployment/openshift-mcp-server --timeout=120s 2>/dev/null || true
echo "removed the producer's objects from $ns; the namespace stays (--namespace removes it)"
