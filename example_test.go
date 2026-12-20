package flashbrowse_test

import (
	"context"
	"fmt"
	"log"

	flashbrowse "github.com/nhrbuilds/flashbrowse-go"
)

// ExampleClient_Open renders a page and prints the action tree the native
// binary wrote, unchanged.
func ExampleClient_Open() {
	client := flashbrowse.NewClient(nil)
	tree, err := client.Open(context.Background(), "example.com", nil)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Print(tree)
}

// ExampleClient_StartMCPClient asks the server for its tool list over stdio and
// closes the connection when it is done.
func ExampleClient_StartMCPClient() {
	ctx := context.Background()
	client := flashbrowse.NewClient(nil)

	mcp, err := client.StartMCPClient(ctx, nil, nil)
	if err != nil {
		log.Fatal(err)
	}

	tools, err := mcp.ListTools(ctx)
	if err != nil {
		log.Print(err)
		_ = mcp.Close()
		return
	}
	fmt.Println(len(tools.Tools))
	if err := mcp.Close(); err != nil {
		log.Print(err)
	}
}

// ExamplePtr sets an option to a value, which is how this client tells "unset"
// from "set to the empty string" or to zero.
func ExamplePtr() {
	options := &flashbrowse.OpenOptions{
		SessionID:   flashbrowse.Ptr("demo"),
		TreeOptions: flashbrowse.TreeOptions{MaxDepth: flashbrowse.Ptr(0)},
	}

	fmt.Println(*options.SessionID, *options.MaxDepth, options.Target == nil)
	// Output: demo 0 true
}

// ExampleNewClient configures a client to drive a binary you installed
// yourself, which is the first step of the resolution chain.
func ExampleNewClient() {
	client := flashbrowse.NewClient(&flashbrowse.ClientOptions{
		BinaryPath: "/opt/flashbrowse/flashbrowse",
		Engine:     flashbrowse.EngineFirefox,
	})

	fmt.Println(client.Options().BinaryPath)
	// Output: /opt/flashbrowse/flashbrowse
}
