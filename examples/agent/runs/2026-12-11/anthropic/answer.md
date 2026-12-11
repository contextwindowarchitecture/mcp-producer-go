Three of the 31 cases list R-15.

1. **call-structured-content** (rules R-10, R-13, R-15)
   "The worked example of guides/mcp.md: a complete result with structuredContent becomes one evidence.tool_results item whose body is the canonical structuredContent, with a domain source from the host."

2. **tool-proposal-canonical** (rules R-15, R-13)
   "Every tool definition becomes a proposal with id tool:<producer>/<name> and a canonical body of name, description and inputSchema; the allow-list admits the listed ones, pinning their hashes at first sight, as governance.capabilities items, and declines the rest as not_listed."
   The file-reading tool showed the angle brackets as `&lt;` and `&gt;`. It escapes them everywhere, including the email addresses in commit messages, so the file most likely contains `<producer>` and `<name>` as written above.

3. **tool-proposal-hash-changed** (rules R-15)
   "A listed tool whose definition hash differs from the reviewed one is declined as hash_changed and not admitted; the other listed tools are unaffected."

The commit that added per-tool token budgets is **6463f79344a14809d24f9f36ad62a6c283afff95**. Its subject is "feat: per-tool token budgets and expired rows for cached reads."
