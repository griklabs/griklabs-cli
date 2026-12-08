package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/griklabs/griklabs-cli/internal/api"
)

// mcp serves the MCP tools on stdin and stdout until the client closes stdin.
func (a *app) mcp(args []string) error {
	p, err := a.parseCmd(cmdSpec{name: "mcp"}, args)
	if err != nil || p.handled {
		return err
	}
	d, err := api.ParseDomain(p.domain)
	if err != nil {
		return err
	}
	err = a.mcpServer(d).Run(context.Background(), &mcp.IOTransport{
		Reader: io.NopCloser(a.in),
		Writer: nopWriteCloser{a.out},
	})
	// The client closed stdin: a normal end of the session.
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

// nopWriteCloser makes closing the session leave the writer open.
type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

// mcpServer is the server with the tools of domain d. It sets no logging
// capability, so nothing but the protocol is ever written.
func (a *app) mcpServer(d string) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "griklabs", Version: version()},
		&mcp.ServerOptions{Capabilities: &mcp.ServerCapabilities{}})
	a.addReadTools(s, d)
	a.addWriteTools(s, d)
	a.addRelayTools(s, d)
	return s
}

// addReadTool adds a read-only tool.
func addReadTool[In any](a *app, s *mcp.Server, domain, name, description string,
	check func(In) error, do func(context.Context, *api.Client, In) (any, error)) {
	addTool(a, s, domain, name, description, &mcp.ToolAnnotations{ReadOnlyHint: true}, check, do)
}

// addTool adds a tool. The key is read on each call, after check has accepted
// the input, so bad input never touches the key. The result is one text block
// of compact JSON.
func addTool[In any](a *app, s *mcp.Server, domain, name, description string, hints *mcp.ToolAnnotations,
	check func(In) error, do func(context.Context, *api.Client, In) (any, error)) {
	tool := &mcp.Tool{Name: name, Description: description, Annotations: hints}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		if check != nil {
			if err := check(in); err != nil {
				return nil, nil, err
			}
		}
		c, err := a.newClient(domain)
		if err != nil {
			return nil, nil, err
		}
		v, err := do(ctx, c, in)
		if err != nil {
			return nil, nil, err
		}
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(v); err != nil {
			return nil, nil, err
		}
		text := string(bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
	})
}
