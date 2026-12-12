package mcpserver

import (
	"os"
	"strings"
	"testing"

	mcpv1 "github.com/kubernetes-sigs/mcp-lifecycle-operator/api/v1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"sigs.k8s.io/yaml"
)

// TestAgentManifest holds deploy/odh/agent.yaml to the Kubernetes API and to
// the server manifest beside it: one service account is the caller, bound to
// the one Role, which lets it list MCPServers; the Deployment names the
// MCPServer the server manifest declares and runs with no privilege.
func TestAgentManifest(t *testing.T) {
	raw, err := os.ReadFile("../../deploy/odh/agent.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var (
		sa      *corev1.ServiceAccount
		role    *rbacv1.Role
		binding *rbacv1.RoleBinding
		deploy  *appsv1.Deployment
		kinds   []string
	)
	for _, doc := range strings.Split(string(raw), "\n---") {
		var head struct {
			Kind     string `json:"kind"`
			Metadata struct {
				Name      string `json:"name"`
				Namespace string `json:"namespace"`
			} `json:"metadata"`
		}
		if err := yaml.Unmarshal([]byte(doc), &head); err != nil {
			t.Fatal(err)
		}
		if head.Kind == "" {
			continue
		}
		kinds = append(kinds, head.Kind)
		if head.Metadata.Namespace != "cwa-poc" || head.Metadata.Name != "cwa-agent" {
			t.Errorf("%s is %s/%s, want cwa-poc/cwa-agent", head.Kind, head.Metadata.Namespace, head.Metadata.Name)
		}
		var into any
		switch head.Kind {
		case "ServiceAccount":
			sa = &corev1.ServiceAccount{}
			into = sa
		case "Role":
			role = &rbacv1.Role{}
			into = role
		case "RoleBinding":
			binding = &rbacv1.RoleBinding{}
			into = binding
		case "Deployment":
			deploy = &appsv1.Deployment{}
			into = deploy
		case "ImageStream", "BuildConfig":
			continue // OpenShift types; the head check is all this module has for them
		default:
			t.Errorf("unexpected kind %s", head.Kind)
			continue
		}
		if err := yaml.UnmarshalStrict([]byte(doc), into); err != nil {
			t.Errorf("%s: %v", head.Kind, err)
		}
	}
	if sa == nil || role == nil || binding == nil || deploy == nil {
		t.Fatalf("kinds %v: want ServiceAccount, Role, RoleBinding and Deployment", kinds)
	}

	// The caller: one service account, bound to the one Role.
	if binding.RoleRef.Kind != "Role" || binding.RoleRef.Name != role.Name {
		t.Errorf("binding refers to %s %s, want Role %s", binding.RoleRef.Kind, binding.RoleRef.Name, role.Name)
	}
	if len(binding.Subjects) != 1 || binding.Subjects[0].Kind != "ServiceAccount" || binding.Subjects[0].Name != sa.Name || binding.Subjects[0].Namespace != sa.Namespace {
		t.Errorf("binding subjects %+v, want the service account %s/%s", binding.Subjects, sa.Namespace, sa.Name)
	}
	pod := deploy.Spec.Template.Spec
	if pod.ServiceAccountName != sa.Name {
		t.Errorf("pod runs as %q, want %q", pod.ServiceAccountName, sa.Name)
	}
	if pod.AutomountServiceAccountToken == nil || !*pod.AutomountServiceAccountToken {
		t.Error("the token must be mounted: it is the caller's bearer token")
	}

	// Discovery: the Role must let the service account list MCPServers, and
	// nothing in it may write.
	var lists bool
	for _, rule := range role.Rules {
		for _, verb := range rule.Verbs {
			switch verb {
			case "get", "list", "watch":
			default:
				t.Errorf("rule %v grants %q; the caller reads only", rule.Resources, verb)
			}
		}
		for _, g := range rule.APIGroups {
			if g == mcpv1.GroupVersion.Group && has(rule.Resources, "mcpservers") && has(rule.Verbs, "list") {
				lists = true
			}
		}
	}
	if !lists {
		t.Error("the Role does not let the service account list mcpservers")
	}

	// The container: names the MCPServer the server manifest declares, runs
	// unprivileged, and records under /runs.
	if len(pod.Containers) != 1 {
		t.Fatalf("%d containers, want 1", len(pod.Containers))
	}
	c := pod.Containers[0]
	server := serverManifestKey(t)
	var producer string
	for _, e := range c.Env {
		if e.Name == "CWA_PRODUCER" {
			producer = e.Value
		}
	}
	if producer != server {
		t.Errorf("CWA_PRODUCER is %q; the server manifest declares %q", producer, server)
	}
	if pod.SecurityContext == nil || pod.SecurityContext.RunAsNonRoot == nil || !*pod.SecurityContext.RunAsNonRoot {
		t.Error("the pod must run as non-root")
	}
	if c.SecurityContext == nil || c.SecurityContext.AllowPrivilegeEscalation == nil || *c.SecurityContext.AllowPrivilegeEscalation ||
		c.SecurityContext.Capabilities == nil || !has(capabilities(c.SecurityContext.Capabilities.Drop), "ALL") {
		t.Error("the container must drop all capabilities and allow no privilege escalation")
	}
	var runs bool
	for _, m := range c.VolumeMounts {
		if m.MountPath == "/runs" {
			runs = true
		}
	}
	if !runs {
		t.Error("nothing is mounted at /runs, where cwa-run records")
	}
}

// serverManifestKey returns <namespace>/<name> of the MCPServer in
// deploy/odh/openshift-mcp-server.yaml.
func serverManifestKey(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../../deploy/odh/openshift-mcp-server.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, doc := range strings.Split(string(raw), "\n---") {
		var server mcpv1.MCPServer
		if err := yaml.Unmarshal([]byte(doc), &server); err != nil {
			t.Fatal(err)
		}
		if server.Kind == "MCPServer" {
			return server.Namespace + "/" + server.Name
		}
	}
	t.Fatal("no MCPServer in the server manifest")
	return ""
}

func has(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func capabilities(caps []corev1.Capability) []string {
	out := make([]string, len(caps))
	for i, c := range caps {
		out[i] = string(c)
	}
	return out
}
