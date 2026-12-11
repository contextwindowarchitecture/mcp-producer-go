package gosdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/contextwindowarchitecture/mcp-producer-go/capability"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer"
	"github.com/contextwindowarchitecture/mcp-producer-go/producer/wire"
)

// MCP method and notification names the binding observes.
const (
	methodListTools                 = "tools/list"
	methodCallTool                  = "tools/call"
	methodListResources             = "resources/list"
	methodReadResource              = "resources/read"
	methodGetPrompt                 = "prompts/get"
	notificationToolListChanged     = "notifications/tools/list_changed"
	notificationResourceListChanged = "notifications/resources/list_changed"
	notificationResourceUpdated     = "notifications/resources/updated"
)

// Options configure a Binding.
type Options struct {
	// Producer, Hooks and Capability are passed to the mapper and to
	// capability.ProposeAll.
	Producer   producer.Options
	Hooks      producer.Hooks
	Capability capability.Options
	// DropCachedReads stops the binding from carrying read items forward.
	// The SDK serves a resources/read whose result had a positive ttlMs from
	// its own cache until the ttl elapses or the server sends
	// resources/updated, and a served read never reaches the middleware. By
	// default the binding therefore keeps the items of such a read and puts
	// them in every Batch until they expire or the server invalidates them,
	// with their original freshness, so a host that reads the resource again
	// in a later model call still has its items. Set DropCachedReads to emit
	// each read's items once.
	DropCachedReads bool
	// Now returns the receipt time of a result; time.Now when nil.
	Now func() time.Time
	// ID names the n-th request of a method: "call_1", "read_1", "prompt_1"
	// when nil. The host overrides it to use its own ids.
	ID func(method string, n int) string
}

// Binding is the producer attached to one mcp.Client. Use one Client, and so
// one Binding, per MCP server: the Context names that server.
type Binding struct {
	ctx    producer.Context
	opts   Options
	mapper *producer.Mapper

	mu         sync.Mutex
	counts     map[string]int
	items      []producer.Item
	suppressed []producer.Suppressed
	tools      toolsSnapshot
	resources  map[string]*mcp.Resource
	kept       map[string]keptRead
}

// toolsSnapshot is the last complete tools/list, with its freshness.
type toolsSnapshot struct {
	tools    []*mcp.Tool
	received time.Time
	expires  time.Time
	stale    bool
	listed   bool
}

// keptRead holds the items of a read the SDK may still serve from its cache.
type keptRead struct {
	items   []producer.Item
	expires time.Time
}

// Attach binds the producer to client as sending and receiving middleware
// and returns the Binding the host reads from. Call it before Connect.
func Attach(client *mcp.Client, ctx producer.Context, opts Options) *Binding {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.ID == nil {
		opts.ID = func(method string, n int) string {
			prefix := map[string]string{methodCallTool: "call", methodReadResource: "read", methodGetPrompt: "prompt"}[method]
			return fmt.Sprintf("%s_%d", prefix, n)
		}
	}
	b := &Binding{
		ctx:       ctx,
		opts:      opts,
		mapper:    producer.New(ctx, opts.Producer, opts.Hooks),
		counts:    map[string]int{},
		resources: map[string]*mcp.Resource{},
		kept:      map[string]keptRead{},
	}
	client.AddSendingMiddleware(b.sending)
	client.AddReceivingMiddleware(b.receiving)
	return b
}

// ClientOptions returns base, or new options when base is nil, with the
// list-changed handlers set, so that the SDK subscribes to
// tools/list_changed and resources/list_changed on a 2026-07-28 server and
// the binding's receiving middleware sees them. Without handlers the SDK
// never subscribes and the proposal snapshot is only refreshed by ttlMs.
// Handlers already set in base are kept.
func ClientOptions(base *mcp.ClientOptions) *mcp.ClientOptions {
	opts := &mcp.ClientOptions{}
	if base != nil {
		copied := *base
		opts = &copied
	}
	if opts.ToolListChangedHandler == nil {
		opts.ToolListChangedHandler = func(context.Context, *mcp.ToolListChangedRequest) {}
	}
	if opts.ResourceListChangedHandler == nil {
		opts.ResourceListChangedHandler = func(context.Context, *mcp.ResourceListChangedRequest) {}
	}
	return opts
}

// Batch returns the items mapped since the last call, as the one batch for
// this model call, with the report of what was suppressed, and resets both.
// Unless Options.DropCachedReads is set it also carries the items of earlier
// reads the SDK may still serve from its cache; see Options. The first Batch
// after such a read's ttlMs has elapsed lists its items in excluded with
// reason expired and stage producer, as guides/mcp.md asks, and later ones
// omit them. The host validates the batch with producer.Validate before the
// freeze.
func (b *Binding) Batch() (*producer.Batch, producer.Report) {
	b.mu.Lock()
	defer b.mu.Unlock()
	batch := producer.NewBatch()
	batch.Add(b.items...)
	if !b.opts.DropCachedReads {
		seen := map[string]bool{}
		for _, it := range b.items {
			seen[it.ID] = true
		}
		now := b.opts.Now()
		for uri, k := range b.kept {
			for _, it := range k.items {
				if seen[it.ID] {
					continue
				}
				if now.Before(k.expires) {
					batch.Add(it)
				} else {
					// A read the SDK may still serve has outlived its ttlMs:
					// the guide has it excluded as expired where it shows,
					// once, rather than dropped in silence.
					batch.Excluded = append(batch.Excluded, producer.Excluded{ItemID: it.ID, Reason: "expired", Stage: "producer"})
				}
			}
			if !now.Before(k.expires) {
				delete(b.kept, uri)
			}
		}
		sort.Slice(batch.Excluded, func(i, j int) bool { return batch.Excluded[i].ItemID < batch.Excluded[j].ItemID })
	}
	report := producer.Report{Suppressed: b.suppressed}
	if report.Suppressed == nil {
		report.Suppressed = []producer.Suppressed{}
	}
	b.items, b.suppressed = nil, nil
	return batch, report
}

// Proposals returns one proposal per tool of the last complete tools/list,
// and whether that list is still fresh: listed, not invalidated by
// tools/list_changed, and within its ttlMs when the server gave one. A host
// that sees fresh == false lists again before proposing.
func (b *Binding) Proposals() ([]capability.Proposal, bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.tools.listed {
		return nil, false, nil
	}
	var tools []wire.Tool
	if err := convert(b.tools.tools, &tools); err != nil {
		return nil, false, err
	}
	proposals, err := capability.ProposeAll(b.ctx.ProducerID, tools, b.opts.Capability)
	if err != nil {
		return nil, false, err
	}
	return proposals, b.toolsFresh(b.opts.Now()), nil
}

// Tools returns the tools of the last complete tools/list.
func (b *Binding) Tools() []*mcp.Tool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]*mcp.Tool(nil), b.tools.tools...)
}

func (b *Binding) toolsFresh(now time.Time) bool {
	if !b.tools.listed || b.tools.stale {
		return false
	}
	return b.tools.expires.IsZero() || now.Before(b.tools.expires)
}

// sending observes the client's requests and their results.
func (b *Binding) sending(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		switch method {
		case methodListTools:
			return b.listTools(ctx, next, method, req)
		case methodCallTool:
			return b.callTool(ctx, next, method, req)
		case methodListResources:
			res, err := next(ctx, method, req)
			if lr, ok := res.(*mcp.ListResourcesResult); ok && err == nil {
				b.mu.Lock()
				for _, r := range lr.Resources {
					b.resources[r.URI] = r
				}
				b.mu.Unlock()
			}
			return res, err
		case methodReadResource:
			return b.readResource(ctx, next, method, req)
		case methodGetPrompt:
			return b.getPrompt(ctx, next, method, req)
		}
		return next(ctx, method, req)
	}
}

// receiving invalidates the caches on the server's notifications.
func (b *Binding) receiving(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		switch method {
		case notificationToolListChanged:
			b.mu.Lock()
			b.tools.stale = true
			b.mu.Unlock()
		case notificationResourceListChanged:
			b.mu.Lock()
			b.resources = map[string]*mcp.Resource{}
			b.mu.Unlock()
		case notificationResourceUpdated:
			if p, ok := req.GetParams().(*mcp.ResourceUpdatedNotificationParams); ok {
				b.mu.Lock()
				for uri := range b.kept {
					if uri == p.URI || strings.HasPrefix(uri, p.URI) {
						delete(b.kept, uri)
					}
				}
				b.mu.Unlock()
			}
		}
		return next(ctx, method, req)
	}
}

func (b *Binding) listTools(ctx context.Context, next mcp.MethodHandler, method string, req mcp.Request) (mcp.Result, error) {
	res, err := next(ctx, method, req)
	lr, ok := res.(*mcp.ListToolsResult)
	if err != nil || !ok {
		return res, err
	}
	cursor := ""
	if params, ok := req.GetParams().(*mcp.ListToolsParams); ok && params != nil {
		cursor = params.Cursor
	}
	now := b.opts.Now()
	b.mu.Lock()
	defer b.mu.Unlock()
	if cursor == "" {
		b.tools = toolsSnapshot{received: now, listed: true}
		if lr.TTLMs > 0 {
			b.tools.expires = now.Add(time.Duration(lr.TTLMs) * time.Millisecond)
		}
	}
	b.tools.tools = append(b.tools.tools, lr.Tools...)
	return res, nil
}

func (b *Binding) callTool(ctx context.Context, next mcp.MethodHandler, method string, req mcp.Request) (mcp.Result, error) {
	res, err := next(ctx, method, req)
	params, _ := req.GetParams().(*mcp.CallToolParams)
	if params == nil {
		return res, err
	}
	call := producer.Call{Tool: params.Name, ReceivedAt: b.opts.Now()}
	if params.Arguments != nil {
		call.Arguments, _ = json.Marshal(params.Arguments)
	}
	if err != nil {
		call.Error = wireError(err)
	} else if r, ok := res.(*mcp.CallToolResult); ok {
		var result wire.CallToolResult
		if cerr := convert(r, &result); cerr != nil {
			return res, errors.Join(err, cerr)
		}
		call.Result = &result
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	call.ID = b.nextID(method)
	call.ReadOnlyHint = b.readOnlyHint(params.Name)
	items, suppressed, merr := b.mapper.MapCall(call)
	if merr != nil {
		return res, errors.Join(err, merr)
	}
	b.items = append(b.items, items...)
	b.suppressed = append(b.suppressed, suppressed...)
	return res, err
}

func (b *Binding) readResource(ctx context.Context, next mcp.MethodHandler, method string, req mcp.Request) (mcp.Result, error) {
	res, err := next(ctx, method, req)
	params, _ := req.GetParams().(*mcp.ReadResourceParams)
	if params == nil {
		return res, err
	}
	purpose, query := purposeFrom(ctx)
	read := producer.Read{URI: params.URI, Purpose: purpose, Query: query, ReceivedAt: b.opts.Now()}
	ttl := 0
	if err != nil {
		read.Error = wireError(err)
	} else if r, ok := res.(*mcp.ReadResourceResult); ok {
		var result wire.ReadResourceResult
		if cerr := convert(r, &result); cerr != nil {
			return res, cerr
		}
		read.Result = &result
		ttl = r.TTLMs
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	read.ID = b.nextID(method)
	if r, ok := b.resources[params.URI]; ok && r.Annotations != nil {
		read.LastModified = r.Annotations.LastModified
	}
	items, suppressed, merr := b.mapper.MapResource(read)
	if merr != nil {
		return res, errors.Join(err, merr)
	}
	b.items = append(b.items, items...)
	b.suppressed = append(b.suppressed, suppressed...)
	// The SDK caches this result for ttlMs; keep its items as long.
	delete(b.kept, params.URI)
	if ttl > 0 && len(items) > 0 && !b.opts.DropCachedReads {
		b.kept[params.URI] = keptRead{items: items, expires: read.ReceivedAt.Add(time.Duration(ttl) * time.Millisecond)}
	}
	return res, err
}

func (b *Binding) getPrompt(ctx context.Context, next mcp.MethodHandler, method string, req mcp.Request) (mcp.Result, error) {
	res, err := next(ctx, method, req)
	params, _ := req.GetParams().(*mcp.GetPromptParams)
	r, ok := res.(*mcp.GetPromptResult)
	if err != nil || !ok || params == nil {
		return res, err
	}
	var result wire.GetPromptResult
	if cerr := convert(r, &result); cerr != nil {
		return res, cerr
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	prompt := producer.Prompt{ID: b.nextID(method), Name: params.Name, Result: &result, ReceivedAt: b.opts.Now()}
	items, suppressed, merr := b.mapper.ResourceItems(prompt)
	if merr != nil {
		return res, merr
	}
	b.items = append(b.items, items...)
	b.suppressed = append(b.suppressed, suppressed...)
	return res, nil
}

// nextID numbers the request; the caller holds b.mu.
func (b *Binding) nextID(method string) string {
	b.counts[method]++
	return b.opts.ID(method, b.counts[method])
}

// readOnlyHint is the tool's readOnlyHint from the last tools/list, nil
// when the tool or its annotations are unknown; the caller holds b.mu.
func (b *Binding) readOnlyHint(name string) *bool {
	for _, t := range b.tools.tools {
		if t.Name == name && t.Annotations != nil {
			v := t.Annotations.ReadOnlyHint
			return &v
		}
	}
	return nil
}

// wireError turns the SDK's error into the JSON-RPC error the mapper reports.
// A transport error, which has no code, is reported with code 0 and the
// error text, so the batch records that the call produced nothing.
func wireError(err error) *wire.Error {
	var rpc *jsonrpc.Error
	if errors.As(err, &rpc) {
		return &wire.Error{Code: rpc.Code, Message: rpc.Message, Data: rpc.Data}
	}
	return &wire.Error{Message: err.Error()}
}

// convert copies an SDK value into a wire value through its JSON form.
func convert(from, to any) error {
	raw, err := json.Marshal(from)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, to)
}

type purposeKey struct{}

type purposeValue struct {
	purpose producer.Purpose
	query   string
}

// ForKnowledge marks the reads made with ctx as bound for evidence.knowledge,
// reranked against query. Without it a read is a tool result.
func ForKnowledge(ctx context.Context, query string) context.Context {
	return context.WithValue(ctx, purposeKey{}, purposeValue{producer.PurposeKnowledge, query})
}

func purposeFrom(ctx context.Context) (producer.Purpose, string) {
	if v, ok := ctx.Value(purposeKey{}).(purposeValue); ok {
		return v.purpose, v.query
	}
	return producer.PurposeToolResults, ""
}
