package main

import (
	"fmt"
	"strings"

	"github.com/contextwindowarchitecture/mcp-producer-go/examples/internal/cwa"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer"
)

// profile is one configuration of the example: the route, the tools the
// stub policy admits per producer and the default task. run.json records
// the profile's name so a replay rebuilds the same route.
type profile struct {
	route   cwa.Route
	allowed map[string][]string
	task    task
}

// checkoutProfile is the default: two mcp producers, the filesystem server
// as fs and the git server as git, both limited to evidence.tool_results,
// over stdio and confined to one checkout.
func checkoutProfile() profile {
	return profile{
		route: cwa.Route{
			Name: "checkout-qa", Version: "poc/v1",
			Tenant: "example", User: "operator", Task: "answer",
			Instructions: "You answer questions about one Git checkout. The user message holds what earlier tool calls observed, under observation, each with the id of the call that made it; your own earlier turns, under history; the state of the loop, under task; and the question, under query. " +
				"Call a tool when the observations do not answer the question. When they do, answer in plain text and call no tool.",
			Producers: []cwa.Producer{
				{ID: "fs", Slots: []string{producer.SlotToolResults}},
				{ID: "git", Slots: []string{producer.SlotToolResults}},
			},
			ProfileID: "checkout-tool-agent",
		},
		allowed: map[string][]string{
			"fs":  {"list_allowed_directories", "list_directory", "directory_tree", "read_text_file", "search_files"},
			"git": {"git_log", "git_show"},
		},
		task: defaultTask,
	}
}

// clusterProfile is the run on OpenShift AI: one mcp producer, the
// openshift-mcp-server the MCP lifecycle operator deployed, reached over
// Streamable HTTP with the caller's bearer token. The producer id is the
// MCPServer's <namespace>/<name>, as discovery/mcpserver reports it, and
// scope.user is the caller whose token the host forwards. The snapshot
// schema requires scope.tenant, and ODH has no tenant, so the host chooses
// one: the MCPServer's namespace unless tenant is given (docs/odh.md,
// Identity on the passthrough path). The allowed tools are read-only tools
// of the server's core toolset.
func clusterProfile(producerID, user, tenant string) profile {
	if tenant == "" {
		tenant, _, _ = strings.Cut(producerID, "/")
	}
	return profile{
		route: cwa.Route{
			Name: "cluster-qa", Version: "poc/v1",
			Tenant: tenant, User: user, Task: "answer",
			Instructions: "You answer questions about one OpenShift cluster through its read-only tools. The user message holds what earlier tool calls observed, under observation, each with the id of the call that made it; your own earlier turns, under history; the state of the loop, under task; and the question, under query. " +
				"Call a tool when the observations do not answer the question. When they do, answer in plain text and call no tool.",
			Producers: []cwa.Producer{{ID: producerID, Slots: []string{producer.SlotToolResults}}},
			ProfileID: "cluster-tool-agent",
		},
		allowed: map[string][]string{
			producerID: {"pods_list_in_namespace", "pods_get", "resources_list", "resources_get", "events_list"},
		},
		task: clusterTask,
	}
}

// clusterTask asks about the namespace the server itself runs in. The
// expected strings are the image digest the manifest pins, the container
// port and the pod phase.
var clusterTask = task{
	Text: "In the namespace cwa-poc: list the pods with their status; for the pod whose name starts with openshift-mcp-server, give the full image reference it runs, the service account it uses and its container port; then name every Service in the namespace. " +
		"Answer in plain text once you have what you need.",
	Expect: []string{"sha256:2435ffc744a763df4df29369b222ff4dac98a23ac10493ecf464b7ececd483e0", "8080", "Running"},
}

// profiles are the profiles by name, rebuilt from a run's settings. Runs
// recorded before profiles existed name none and are the checkout profile.
// Tests add their own.
var profiles = map[string]func(settings) profile{
	"":         func(settings) profile { return checkoutProfile() },
	"checkout": func(settings) profile { return checkoutProfile() },
	"cluster":  func(s settings) profile { return clusterProfile(s.ProducerID, s.User, s.Tenant) },
}

// profileFor rebuilds the profile a run.json names.
func profileFor(s settings) (profile, error) {
	f, ok := profiles[s.Profile]
	if !ok {
		return profile{}, fmt.Errorf("unknown profile %q", s.Profile)
	}
	return f(s), nil
}
