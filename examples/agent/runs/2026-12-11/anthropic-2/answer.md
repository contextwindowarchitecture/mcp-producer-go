Three of the 31 cases list R-15.

1. **call-structured-content**: "The worked example of guides/mcp.md: a complete result with structuredContent becomes one evidence.tool_results item whose body is the canonical structuredContent, with a domain source from the host."

2. **tool-proposal-canonical**: "Every tool definition becomes a proposal with id tool:<producer>/<name> and a canonical body of name, description and inputSchema; the allow-list admits the listed ones, pinning their hashes at first sight, as governance.capabilities items, and declines the rest as not_listed."

3. **tool-proposal-hash-changed**: "A listed tool whose definition hash differs from the reviewed one is declined as hash_changed and not admitted; the other listed tools are unaffected."

In the tool output, the angle brackets in "tool:<producer>/<name>" arrived escaped as "&lt;" and "&gt;". I've written them as plain < and >, which is most likely what the file contains.

The commit that added per-tool token budgets is **6463f79344a14809d24f9f36ad62a6c283afff95**. Its subject is "feat: per-tool token budgets and expired rows for cached reads".
