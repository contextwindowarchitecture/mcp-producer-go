package mcpserver

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	mcpv1 "github.com/kubernetes-sigs/mcp-lifecycle-operator/api/v1"
	mcpv1alpha1 "github.com/kubernetes-sigs/mcp-lifecycle-operator/api/v1alpha1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

// DefaultLabel is the opt-in label an MCPServer carries to be discovered.
// The group is the one Open Data Hub already uses on MCPServer objects;
// the name awaits agreement with its maintainers (mapping.md, open
// question 1), so Options.Label overrides it.
const DefaultLabel = "mcp.opendatahub.io/cwa-producer"

// The condition types the operator sets on an MCPServer, as its API
// documents them. The gate needs all three True.
const (
	ConditionAccepted  = "Accepted"
	ConditionAvailable = "Available"
	ConditionVerified  = "Verified"
)

// Options configure discovery.
type Options struct {
	// Label is the opt-in label; DefaultLabel when empty. Its value must be
	// "true".
	Label string
	// Namespaces restricts discovery to these namespaces, each listed on
	// its own, so a namespaced Role suffices; empty lists the cluster.
	Namespaces []string
	// ProducerID names the producer for an MCPServer: "<namespace>/<name>"
	// when nil. The id is the application's key in its route policy, never
	// the server's self-reported name.
	ProducerID func(*mcpv1.MCPServer) string
}

func (o Options) label() string {
	if o.Label == "" {
		return DefaultLabel
	}
	return o.Label
}

func (o Options) producerID(s *mcpv1.MCPServer) string {
	if o.ProducerID != nil {
		return o.ProducerID(s)
	}
	return s.Namespace + "/" + s.Name
}

func (o Options) inNamespaces(ns string) bool {
	if len(o.Namespaces) == 0 {
		return true
	}
	for _, n := range o.Namespaces {
		if n == ns {
			return true
		}
	}
	return false
}

// Server is one ready MCPServer, as a host connects to it.
type Server struct {
	// Key is the object's namespace and name.
	Key types.NamespacedName
	// ProducerID is the id the host binds to the server's batches.
	ProducerID string
	// Endpoint is status.verifiedEndpointURL: the in-cluster Service URL,
	// path included, that the operator's handshake verified. A gateway
	// address in status.address.url never replaces it.
	Endpoint string
	// TLS is spec.transport.tls when set: whether the endpoint speaks HTTPS
	// and which CA bundle Secret to trust.
	TLS *mcpv1.TLSClientConfig
	// Stateless is spec.mcp.stateless: the server holds no session and
	// sends no notifications, so a host relists tools per session.
	Stateless bool
	// ServerInfo is status.serverInfo, self-reported by the server during
	// the handshake. Display and logging only.
	ServerInfo *mcpv1.MCPServerInfo
	// Generation is the object generation the status describes.
	Generation int64
	// APIVersion is the version the object was read as: VersionV1, or
	// VersionV1alpha1 when the cluster serves only that and the object was
	// converted (FromV1alpha1). Set by List and Reconciler, not Ready.
	APIVersion string
}

// Ready reports whether s passes the discovery gate and, when it does, the
// Server to connect to. When it does not, reason says which check failed:
// "not_labelled", "namespace", "stale_status", "<condition>_<status>" such
// as "Verified_False", or "no_verified_endpoint".
func Ready(s *mcpv1.MCPServer, opts Options) (Server, bool, string) {
	if s.Labels[opts.label()] != "true" {
		return Server{}, false, "not_labelled"
	}
	if !opts.inNamespaces(s.Namespace) {
		return Server{}, false, "namespace"
	}
	if s.Status.ObservedGeneration != s.Generation {
		return Server{}, false, "stale_status"
	}
	for _, typ := range []string{ConditionAccepted, ConditionAvailable, ConditionVerified} {
		status := metav1.ConditionUnknown
		for _, c := range s.Status.Conditions {
			if c.Type == typ {
				status = c.Status
				break
			}
		}
		if status != metav1.ConditionTrue {
			return Server{}, false, typ + "_" + string(status)
		}
	}
	if strings.TrimSpace(s.Status.VerifiedEndpointURL) == "" {
		return Server{}, false, "no_verified_endpoint"
	}
	out := Server{
		Key:        types.NamespacedName{Namespace: s.Namespace, Name: s.Name},
		ProducerID: opts.producerID(s),
		Endpoint:   s.Status.VerifiedEndpointURL,
		ServerInfo: s.Status.ServerInfo,
		Generation: s.Generation,
	}
	if s.Spec.Transport != nil {
		out.TLS = s.Spec.Transport.TLS
	}
	if s.Spec.MCP.Stateless != nil {
		out.Stateless = *s.Spec.MCP.Stateless
	}
	return out, true, ""
}

// List returns the ready servers the client can see, sorted by key. With
// Namespaces set it lists each namespace on its own, so a Role in those
// namespaces is enough; otherwise it lists at cluster scope. It lists v1
// and, when the cluster does not serve it, v1alpha1 converted through
// FromV1alpha1. The client's scheme must register the version the cluster
// serves.
func List(ctx context.Context, c client.Reader, opts Options) ([]Server, error) {
	scopes := []string{""}
	if len(opts.Namespaces) > 0 {
		scopes = opts.Namespaces
	}
	out := []Server{}
	for _, ns := range scopes {
		servers, err := listIn(ctx, c, opts, ns)
		if err != nil {
			return nil, err
		}
		out = append(out, servers...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key.String() < out[j].Key.String() })
	return out, nil
}

// listIn lists one namespace, or the cluster when ns is empty.
func listIn(ctx context.Context, c client.Reader, opts Options, ns string) ([]Server, error) {
	listOpts := []client.ListOption{client.MatchingLabels{opts.label(): "true"}}
	if ns != "" {
		listOpts = append(listOpts, client.InNamespace(ns))
	}
	var list mcpv1.MCPServerList
	var out []Server
	err := c.List(ctx, &list, listOpts...)
	switch {
	case err == nil:
		for i := range list.Items {
			if s, ok, _ := Ready(&list.Items[i], opts); ok {
				s.APIVersion = VersionV1
				out = append(out, s)
			}
		}
	case unserved(err):
		var alpha mcpv1alpha1.MCPServerList
		if err := c.List(ctx, &alpha, listOpts...); err != nil {
			return nil, fmt.Errorf("mcpserver: list v1alpha1: %w", err)
		}
		for i := range alpha.Items {
			converted, err := FromV1alpha1(&alpha.Items[i])
			if err != nil {
				return nil, err
			}
			if s, ok, _ := Ready(converted, opts); ok {
				s.APIVersion = VersionV1alpha1
				out = append(out, s)
			}
		}
	default:
		return nil, fmt.Errorf("mcpserver: list: %w", err)
	}
	return out, nil
}

// unserved reports whether an error says the API server, or a fake
// client's scheme, does not know mcp.x-k8s.io/v1.
func unserved(err error) bool {
	return meta.IsNoMatchError(err) || runtime.IsNotRegisteredError(err)
}

// groupKind is MCPServer's group and kind, whatever the version.
var groupKind = schema.GroupKind{Group: mcpv1.GroupVersion.Group, Kind: "MCPServer"}

// EventType says what changed for a server.
type EventType string

const (
	// Added: the server became ready.
	Added EventType = "added"
	// Updated: a ready server's endpoint, TLS, statelessness or generation changed.
	Updated EventType = "updated"
	// Removed: a ready server stopped being ready, or was deleted; Reason
	// says why, as Ready reports it, or "deleted".
	Removed EventType = "removed"
)

// Event is one change Reconciler reports.
type Event struct {
	Type   EventType
	Server Server
	Reason string
}

// Reconciler watches labelled MCPServers through a controller-runtime
// manager and calls Handler with each change in readiness. It keeps the
// last ready Server per object; Servers returns them.
type Reconciler struct {
	Client  client.Reader
	Options Options
	Handler func(Event)
	// Version is the API version to watch and read: VersionV1 (the default
	// when empty) or VersionV1alpha1. SetupWithManager sets it from the
	// manager's REST mapper when empty, so a host need not know which build
	// of the operator the cluster runs.
	Version string

	mu    sync.Mutex
	ready map[types.NamespacedName]Server
}

// SetupWithManager registers the reconciler for MCPServers carrying the
// opt-in label.
func (r *Reconciler) SetupWithManager(mgr ctrl.Manager) error {
	if r.Client == nil {
		r.Client = mgr.GetClient()
	}
	if r.Version == "" {
		mapping, err := mgr.GetRESTMapper().RESTMapping(groupKind)
		if err != nil {
			return fmt.Errorf("mcpserver: which version the cluster serves: %w", err)
		}
		r.Version = mapping.GroupVersionKind.Version
	}
	var watched client.Object = &mcpv1.MCPServer{}
	if r.Version == VersionV1alpha1 {
		watched = &mcpv1alpha1.MCPServer{}
	}
	labelled, err := predicate.LabelSelectorPredicate(metav1.LabelSelector{MatchLabels: map[string]string{r.Options.label(): "true"}})
	if err != nil {
		return err
	}
	// A deletion must reach Reconcile even though the deleted object no
	// longer matches the label: the predicate above drops it, so deletions
	// pass through a second predicate that admits them.
	deletions := predicate.Funcs{
		CreateFunc:  func(event.CreateEvent) bool { return false },
		UpdateFunc:  func(event.UpdateEvent) bool { return false },
		DeleteFunc:  func(event.DeleteEvent) bool { return true },
		GenericFunc: func(event.GenericEvent) bool { return false },
	}
	return ctrl.NewControllerManagedBy(mgr).
		Named("cwa-mcpserver-discovery").
		For(watched, builder.WithPredicates(predicate.Or(labelled, deletions))).
		Complete(r)
}

// Reconcile reads one MCPServer and reports the change in its readiness.
func (r *Reconciler) Reconcile(ctx context.Context, req reconcile.Request) (reconcile.Result, error) {
	s, err := r.get(ctx, req.NamespacedName)
	switch {
	case client.IgnoreNotFound(err) != nil:
		return reconcile.Result{}, err
	case err != nil:
		r.drop(req.NamespacedName, "deleted")
		return reconcile.Result{}, nil
	}
	server, ok, reason := Ready(s, r.Options)
	server.APIVersion = r.version()
	if !ok {
		r.drop(req.NamespacedName, reason)
		return reconcile.Result{}, nil
	}
	r.mu.Lock()
	previous, known := r.ready[req.NamespacedName]
	if r.ready == nil {
		r.ready = map[types.NamespacedName]Server{}
	}
	r.ready[req.NamespacedName] = server
	r.mu.Unlock()
	switch {
	case !known:
		r.emit(Event{Type: Added, Server: server})
	case !same(previous, server):
		r.emit(Event{Type: Updated, Server: server})
	}
	return reconcile.Result{}, nil
}

func (r *Reconciler) version() string {
	if r.Version == "" {
		return VersionV1
	}
	return r.Version
}

// get reads one MCPServer as the watched version and returns it as v1.
func (r *Reconciler) get(ctx context.Context, key types.NamespacedName) (*mcpv1.MCPServer, error) {
	if r.version() == VersionV1alpha1 {
		var alpha mcpv1alpha1.MCPServer
		if err := r.Client.Get(ctx, key, &alpha); err != nil {
			return nil, err
		}
		return FromV1alpha1(&alpha)
	}
	var s mcpv1.MCPServer
	if err := r.Client.Get(ctx, key, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// Servers returns the servers currently ready, sorted by key.
func (r *Reconciler) Servers() []Server {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Server, 0, len(r.ready))
	for _, s := range r.ready {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key.String() < out[j].Key.String() })
	return out
}

func (r *Reconciler) drop(key types.NamespacedName, reason string) {
	r.mu.Lock()
	previous, known := r.ready[key]
	delete(r.ready, key)
	r.mu.Unlock()
	if known {
		r.emit(Event{Type: Removed, Server: previous, Reason: reason})
	}
}

func (r *Reconciler) emit(e Event) {
	if r.Handler != nil {
		r.Handler(e)
	}
}

// same compares what a host connects with; ServerInfo is display only and
// does not count.
func same(a, b Server) bool {
	if a.Endpoint != b.Endpoint || a.ProducerID != b.ProducerID || a.Stateless != b.Stateless || a.Generation != b.Generation {
		return false
	}
	switch {
	case a.TLS == nil && b.TLS == nil:
		return true
	case a.TLS == nil || b.TLS == nil:
		return false
	}
	return a.TLS.Enabled == b.TLS.Enabled && fmt.Sprint(a.TLS.CABundleSecret) == fmt.Sprint(b.TLS.CABundleSecret)
}
