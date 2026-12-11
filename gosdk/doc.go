// Package gosdk binds the producer to the official Go SDK for MCP. Attach
// adds sending and receiving middleware to an mcp.Client: every tools/call,
// resources/read and prompts/get result the client receives is mapped as it
// arrives, every tools/list result becomes the proposal snapshot, and the
// notifications tools/list_changed and resources/updated invalidate what the
// binding caches. The host takes the items for one model call with Batch
// and the capability proposals with Proposals. The SDK's types are converted
// to the wire types the mapper reads, so the mapping is the same as for any
// other client.
package gosdk
