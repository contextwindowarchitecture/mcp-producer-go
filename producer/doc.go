// Package producer maps Model Context Protocol results into Context Window
// Architecture producer batches, { items, excluded }, as the specification's
// producer_batch.schema.json defines them and guides/mcp.md maps them.
//
// A host builds a Mapper once per MCP server with the Context it binds to
// that server, feeds it each tools/call result as a Call, and gathers the
// items for one model call into a Batch. The mapper reads MCP wire JSON
// (package wire) and never an SDK's types, so the same inputs give the same
// batch in any implementation. docs/decisions.md lists the choices made where
// the guide leaves one open, and the option or hook that changes each.
package producer
