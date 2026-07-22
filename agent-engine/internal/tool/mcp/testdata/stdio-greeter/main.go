package main

// 供 stdio 冒烟测试使用的最小 MCP Server（CommandTransport）。
import (
	"context"
	"log"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type inArgs struct {
	Name string `json:"name"`
}

type outArgs struct {
	Greeting string `json:"greeting"`
}

func main() {
	server := mcp.NewServer(&mcp.Implementation{Name: "stdio-greeter", Version: "v1"}, nil)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "greet",
		Description: "say hi over stdio",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(_ context.Context, _ *mcp.CallToolRequest, in inArgs) (*mcp.CallToolResult, outArgs, error) {
		return nil, outArgs{Greeting: "stdio:" + in.Name}, nil
	})
	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		log.Fatal(err)
	}
}
