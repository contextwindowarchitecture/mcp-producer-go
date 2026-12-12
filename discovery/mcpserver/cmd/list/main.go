// Command list prints the MCPServers discovery/mcpserver would hand a host,
// read once from the cluster the kubeconfig points at, or from the pod's own
// service account when there is none. With -producer it prints only that
// producer's endpoint, for a shell that starts the host with it.
//
//	go run ./cmd/list -namespace cwa-poc
//	go run ./cmd/list -namespace cwa-poc -producer cwa-poc/openshift-mcp-server
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	mcpv1 "github.com/kubernetes-sigs/mcp-lifecycle-operator/api/v1"
	mcpv1alpha1 "github.com/kubernetes-sigs/mcp-lifecycle-operator/api/v1alpha1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/config"

	mcpdiscovery "github.com/contextwindowarchitecture/mcp-producer-go/discovery/mcpserver"
)

func main() {
	var (
		namespaces = flag.String("namespace", "", "comma-separated namespaces; empty means all")
		label      = flag.String("label", "", "opt-in label; the package default when empty")
		producer   = flag.String("producer", "", "print only the endpoint of this producer id; exit 1 when it is not listed")
	)
	flag.Parse()

	cfg, err := config.GetConfig() // --kubeconfig, KUBECONFIG, in-cluster, then ~/.kube/config
	if err != nil {
		fail(err)
	}
	scheme := runtime.NewScheme()
	if err := mcpv1.AddToScheme(scheme); err != nil {
		fail(err)
	}
	if err := mcpv1alpha1.AddToScheme(scheme); err != nil {
		fail(err)
	}
	c, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		fail(err)
	}
	opts := mcpdiscovery.Options{Label: *label}
	if *namespaces != "" {
		opts.Namespaces = strings.Split(*namespaces, ",")
	}
	servers, err := mcpdiscovery.List(context.Background(), c, opts)
	if err != nil {
		fail(err)
	}
	if *producer != "" {
		for _, s := range servers {
			if s.ProducerID == *producer {
				fmt.Println(s.Endpoint)
				return
			}
		}
		fail(fmt.Errorf("%s is not among the %d ready servers", *producer, len(servers)))
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(servers); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
