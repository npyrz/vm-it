package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/npyrz/vm-it/internal/audit"
	"github.com/npyrz/vm-it/internal/auth"
	"github.com/npyrz/vm-it/internal/files"
)

// MCP is the protocol AI agents use to find and call tools. Agents get their
// own address, their own keys and their own short list of tools: a key made for
// one is worth nothing anywhere else in vmit, and nobody's sign-in works here.

type agentKey struct{}

func (s *Server) mcp() http.Handler {
	schemas := mcp.NewSchemaCache()
	h := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		a, found := r.Context().Value(agentKey{}).(auth.Agent)
		if !found {
			return nil
		}
		return s.tools(r, a, schemas)
	}, &mcp.StreamableHTTPOptions{
		// Nothing is remembered between requests, so a key that's taken away or
		// narrowed stops working from the very next one.
		Stateless: true,
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only the header counts. A browser would send a cookie along by itself.
		key, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		a, found := s.Auth.CheckAgent(key)
		if !found {
			fail(w, http.StatusUnauthorized, errors.New("this address is for AI agents, and needs a key from Control panel, AI agents"))
			return
		}
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), agentKey{}, a)))
	})
}

// agent is one request from an agent, with what it's allowed to do.
type agent struct {
	auth.Agent
	s     *Server
	from  string
	gone  context.Context // ends when the agent hangs up
	files *files.Manager
}

func (a *agent) did(what, note string) {
	a.s.Log.Add(audit.Event{What: what, Note: note, From: a.from, By: a.Label})
}

// tools lists what this agent may use. Tools it may not use aren't there at
// all, so it doesn't waste anyone's time trying them.
func (s *Server) tools(r *http.Request, who auth.Agent, schemas *mcp.SchemaCache) *mcp.Server {
	c := s.Cfg.Get()
	srv := mcp.NewServer(&mcp.Implementation{Name: "vmit", Title: c.DisplayName(), Version: s.Version, WebsiteURL: "https://github.com/npyrz/vm-it"},
		&mcp.ServerOptions{
			SchemaCache:  schemas,
			Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
			Instructions: fmt.Sprintf("These tools work on %q, a computer somewhere else that runs %s. Paths are full paths on that computer, not on yours. "+
				"Call machine_info first: it says what you may do there, and what to leave alone.", c.DisplayName(), s.Vitals.Machine().System),
		})
	a := &agent{Agent: who, s: s, from: from(r), gone: r.Context(), files: s.Files.ForAgent(who.Folders, who.All)}
	a.lookTools(srv)
	if who.Change {
		a.changeTools(srv)
	}
	if who.Run && c.Terminal {
		a.runTools(srv, shellName())
	}
	return srv
}

// AgentTools describes every tool there is, for `vmit mcp`, which offers them
// on behalf of several machines.
func AgentTools(ctx context.Context) ([]*mcp.Tool, error) {
	srv, a := mcp.NewServer(&mcp.Implementation{Name: "vmit"}, nil), &agent{}
	a.lookTools(srv)
	a.changeTools(srv)
	a.runTools(srv, "that computer's own shell")
	ours, theirs := mcp.NewInMemoryTransports()
	if _, err := srv.Connect(ctx, theirs, nil); err != nil {
		return nil, err
	}
	c, err := mcp.NewClient(&mcp.Implementation{Name: "vmit"}, nil).Connect(ctx, ours, nil)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	l, err := c.ListTools(ctx, nil)
	if err != nil {
		return nil, err
	}
	return l.Tools, nil
}

// look describes a tool that changes nothing, which lets agents use it without
// asking their person each time.
func look(name, title, what string) *mcp.Tool {
	no := false
	return &mcp.Tool{Name: name, Title: title, Description: what, Annotations: &mcp.ToolAnnotations{Title: title, ReadOnlyHint: true, DestructiveHint: &no, OpenWorldHint: &no}}
}

func addTool[In any](a *agent, srv *mcp.Server, t *mcp.Tool, f func(context.Context, In) (*mcp.CallToolResult, error)) {
	mcp.AddTool(srv, t, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (res *mcp.CallToolResult, _ any, err error) {
		// This runs outside the web server's own safety net, where a panic would
		// take all of vmit down with it.
		defer func() {
			if p := recover(); p != nil {
				slog.Error("a tool went wrong", "tool", t.Name, "problem", p, "stack", string(debug.Stack()))
				res, err = nil, errors.New("something went wrong inside vmit; its log says what")
			}
		}()
		res, err = f(ctx, in)
		if err != nil {
			code, msg := explain(err)
			if code == http.StatusForbidden {
				a.s.Log.Add(audit.Event{What: "tried to use " + t.Name, Note: msg.Error(), From: a.from, By: a.Label, Bad: true})
			}
			if errors.Is(err, files.ErrOutside) {
				msg = errors.New("that path is outside the folders your key may open")
			}
			return nil, nil, msg
		}
		return res, nil, nil
	})
}

func text(parts ...string) *mcp.CallToolResult {
	res := &mcp.CallToolResult{}
	for _, p := range parts {
		if p != "" {
			res.Content = append(res.Content, &mcp.TextContent{Text: strings.ToValidUTF8(p, "\uFFFD")})
		}
	}
	return res
}
