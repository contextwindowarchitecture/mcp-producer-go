// Package wire holds the Model Context Protocol wire types the producer reads,
// as JSON, for MCP revision 2026-07-28: the result of tools/call, the result of
// resources/read, a Tool from tools/list, content blocks and annotations. It
// depends on the standard library alone, so the mapping over it can be checked
// against fixtures that any MCP client, in any language, can record.
//
// A later MCP revision that changes these shapes is a new package.
package wire

// Revision is the MCP specification revision these types follow.
const Revision = "2026-07-28"
