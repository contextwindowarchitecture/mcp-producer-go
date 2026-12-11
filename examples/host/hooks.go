package main

import (
	"encoding/json"
	"fmt"

	"github.com/contextwindowarchitecture/mcp-producer-go/producer"
)

// kubernetesSource names the object a one-object tool returns, so that two
// reads of the same object share a source and the later one supersedes the
// earlier under supersede: source (mapping.md, section 4.5, item 2). Every
// other tool keeps the default source, the tool name and the arguments'
// hash, so two pages of one list stay apart.
func kubernetesSource(cluster string) func(producer.Call) string {
	return func(call producer.Call) string {
		switch call.Tool {
		case "resources_get", "pods_get":
		default:
			return ""
		}
		var in struct {
			APIVersion string `json:"apiVersion"`
			Kind       string `json:"kind"`
			Namespace  string `json:"namespace"`
			Name       string `json:"name"`
		}
		if err := json.Unmarshal(call.Arguments, &in); err != nil || in.Kind == "" || in.Name == "" {
			return ""
		}
		if in.APIVersion == "" {
			in.APIVersion = "v1"
		}
		if in.Namespace == "" {
			in.Namespace = "default"
		}
		return fmt.Sprintf("k8s:%s/%s/%s/%s/%s", cluster, in.APIVersion, in.Kind, in.Namespace, in.Name)
	}
}

// head gives every body longer than n characters one variant of its first n,
// the shorter body the assembler may take under a token_budget or budget
// pressure before it omits the item.
func head(n int) func(producer.Item) []producer.Variant {
	return func(item producer.Item) []producer.Variant {
		runes := []rune(item.Body)
		if len(runes) <= n {
			return nil
		}
		return []producer.Variant{{ID: item.ID + ".head", Body: string(runes[:n]), Method: "head", Lineage: "extracted"}}
	}
}
