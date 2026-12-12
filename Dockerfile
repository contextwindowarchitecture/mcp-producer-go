# The image deploy/odh/agent.yaml runs: the example agent, the mcp-producer
# command (probe, map, report) and the discovery list, built from this
# checkout. Built on the cluster by a binary build (README, Use on a cluster)
# or by any OCI builder:
#
#   podman build -t cwa-agent .
FROM docker.io/library/golang:1.27 AS build
WORKDIR /src
COPY . .
ENV CGO_ENABLED=0 GOFLAGS=-trimpath
RUN go build -o /out/mcp-producer ./cmd/mcp-producer \
 && (cd examples/agent && go build -o /out/agent .) \
 && (cd discovery/mcpserver && go build -o /out/list ./cmd/list)

FROM registry.access.redhat.com/ubi9/ubi-minimal:9.6
# tar: oc cp copies the recordings out through it.
RUN microdnf install -y tar && microdnf clean all
COPY --from=build /out/ /usr/local/bin/
COPY deploy/odh/cwa-run /usr/local/bin/cwa-run
# Recordings go under /runs; the pod mounts an emptyDir there (agent.yaml).
RUN mkdir -p /runs && chown 1001:0 /runs
USER 1001
WORKDIR /runs
ENTRYPOINT ["/usr/local/bin/cwa-run"]
