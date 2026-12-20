// Package flashbrowse is a Go client for
// [flashbrowse](https://github.com/nhrbuilds/flashbrowse): a browser controller
// that returns a token-compressed accessibility tree with numbered action ids,
// and an MCP server that speaks JSON-RPC over stdio.
//
// A Client finds an installed flashbrowse executable, and when there is none it
// downloads the pinned native release for this platform, verifies its length
// and SHA-256 against the pin bundled with this package, and keeps a verified
// copy in the user cache. Every command returns standard output exactly as the
// binary wrote it:
//
//	client := flashbrowse.NewClient(nil)
//	tree, err := client.Open(ctx, "example.com", nil)
//	if err != nil {
//		return err
//	}
//	fmt.Print(tree)
//
// The MCP server is available through StartMCP, which hands back the child
// process, and through StartMCPClient, which performs the initialize handshake
// with the official Go SDK and returns a typed session:
//
//	client := flashbrowse.NewClient(nil)
//	mcp, err := client.StartMCPClient(ctx, nil, nil)
//	if err != nil {
//		return err
//	}
//	defer mcp.Close()
//	tools, err := mcp.ListTools(ctx)
//
// Failures are typed: errors.As matches *Error, *BinaryError,
// *VerificationError, *TimeoutError, *OutputLimitError, *SessionError,
// *DependencyError, *MCPError, or *MCPTimeoutError, and every one of them
// carries the command, the executable, the exit code or signal, and the tail of
// stderr through the Failure it embeds.
package flashbrowse
