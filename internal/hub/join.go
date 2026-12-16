package hub

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/npyrz/vm-it/internal/server"
)

// Join lets an agent use several machines through one MCP server, which runs on
// the agent's own computer. It keeps its own list, with keys made for agents:
// the desktop app's keys can do everything, so they're never used here.
//
// What the tools are called and how they're described comes from this program,
// never from a machine. One that has been broken into can lie about itself, but
// it can't talk an agent into anything on the others.
type Join struct {
	store   *store
	version string

	mu     sync.Mutex
	ways   map[string]*route
	offers map[string][]string // the tools each machine's key allows, when last seen
	shown  string              // what the agent has been told there is
}

var (
	errAgentKey = errors.New("it doesn't accept that key. It may have been taken away; its owner can make a new one in its Control panel, under AI agents")
	errNoAgents = errors.New("its vmit is too old to let agents in. Update it first")
	errOddReply = errors.New("it answered, but not like vmit does")
)

func OpenJoin(dir, version string) (*Join, error) { return openJoin(dir, version, true) }

func openJoin(dir, version string, keychain bool) (*Join, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s, err := openStore(dir, keychain)
	if err != nil {
		return nil, err
	}
	return &Join{store: s, version: version, ways: map[string]*route{}, offers: map[string][]string{}}, nil
}

func (j *Join) Machines() []Machine { return j.store.all() }

// Find works out how to talk to the machine at an address. If it vouches for
// itself, and not with the trusted fingerprint, Untrusted says what its
// fingerprint is.
func (j *Join) Find(ctx context.Context, address, trusted string) (Machine, error) {
	m, err := find(ctx, address, strings.ToLower(trusted))
	if err != nil {
		return m, err
	}
	var hi hello
	err = call(ctx, j.way(m), "GET", m.URL+"/api/hello", "", nil, &hi)
	m.Name = hi.Name
	return m, err
}

func Untrusted(err error) (fingerprint string, is bool) {
	var t *trustError
	if errors.As(err, &t) {
		return t.fingerprint, true
	}
	return "", false
}

// Add tries the key and then keeps the machine. It returns what the key allows.
func (j *Join) Add(ctx context.Context, m Machine, key string) (string, error) {
	m.Name = oneLine(m.Name)
	if m.Name == "" {
		return "", errors.New("it needs a name")
	}
	for _, x := range j.store.all() {
		if strings.EqualFold(x.Name, m.Name) && x.URL != m.URL {
			return "", fmt.Errorf("there's a machine called %s already. Give this one another name, with --name", x.Name)
		}
	}
	names, err := j.tools(ctx, m, key)
	if err != nil {
		return "", err
	}
	_, _, err = j.store.add(m, key)
	return allows(names), err
}

// oneLine makes a name short and plain. A machine picks its own, and the agent
// reads it.
func oneLine(s string) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) }), " ")
	if r := []rune(s); len(r) > 40 {
		s = strings.TrimSpace(string(r[:40]))
	}
	return s
}

func (j *Join) Remove(name string) error {
	m, found := j.named(name)
	if !found {
		return fmt.Errorf("there's no machine called %q in the list", name)
	}
	return j.store.remove(m.ID)
}

func (j *Join) named(name string) (Machine, bool) {
	for _, m := range j.store.all() {
		if strings.EqualFold(m.Name, strings.TrimSpace(name)) {
			return m, true
		}
	}
	return Machine{}, false
}

func (j *Join) way(m Machine) *http.Transport {
	j.mu.Lock()
	defer j.mu.Unlock()
	x := j.ways[m.URL]
	if x == nil || x.pin != m.Fingerprint {
		x = &route{m.URL, m.Fingerprint, transport(m.URL, m.Fingerprint)}
		j.ways[m.URL] = x
	}
	return x.rt
}

// ---- talking to a machine ----

// keyed adds the key to each request, and remembers what went wrong in words
// that help.
type keyed struct {
	rt  *http.Transport
	key string

	mu      sync.Mutex
	problem error
}

func (k *keyed) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+k.key)
	res, err := k.rt.RoundTrip(r)
	if err != nil {
		if r.Context().Err() == nil || errors.Is(err, context.DeadlineExceeded) {
			err = explain(err)
		}
		k.note(err)
		return nil, err
	}
	switch res.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		k.note(errAgentKey)
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		k.note(errNoAgents)
	case http.StatusOK, http.StatusAccepted, http.StatusNoContent:
	default:
		k.note(errOddReply)
	}
	return res, nil
}

func (k *keyed) note(err error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.problem == nil {
		k.problem = err
	}
}

func (k *keyed) better(err error) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return cmp.Or(k.problem, err)
}

// plain is better, but never in the machine's own words.
func (k *keyed) plain() error { return k.better(errOddReply) }

// connect starts afresh each time. It costs a moment, and in return a machine
// may restart, move networks or take the key away without anything going stale.
func (j *Join) connect(ctx context.Context, m Machine, key string) (*mcp.ClientSession, *keyed, error) {
	k := &keyed{rt: j.way(m), key: key}
	if key == "" {
		return nil, k, errors.New("its key is missing here. Add the machine again")
	}
	c := mcp.NewClient(&mcp.Implementation{Name: "vmit mcp", Version: j.version}, nil)
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	s, err := c.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: m.URL + "/mcp", DisableStandaloneSSE: true, MaxRetries: -1,
		HTTPClient: &http.Client{Transport: k, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}, nil)
	if err != nil {
		return nil, k, k.plain()
	}
	return s, k, nil
}

func (j *Join) tools(ctx context.Context, m Machine, key string) ([]string, error) {
	s, k, err := j.connect(ctx, m, key)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	l, err := s.ListTools(ctx, nil)
	if err != nil {
		return nil, k.plain()
	}
	names := []string{}
	for _, t := range l.Tools {
		names = append(names, t.Name)
	}
	return names, nil
}

func allows(tools []string) string {
	out := []string{"look around"}
	if slices.Contains(tools, "write_file") {
		out = append(out, "change files")
	}
	if slices.Contains(tools, "run_command") {
		out = append(out, "run commands")
	}
	return strings.Join(out, ", ")
}

// ---- the server ----

// Serve answers one agent, until it hangs up.
func (j *Join) Serve(ctx context.Context, t mcp.Transport) error {
	known, err := server.AgentTools(ctx)
	if err != nil {
		return err
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: "vmit", Title: "vmit machines", Version: j.version}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{ListChanged: true}},
		Instructions: "These tools work on other computers, which their person looks after with vmit. Say which one in machine; paths are full paths on that computer. " +
			"Call machines first to see which there are. Before doing anything on one, call machine_info for it: it says what you may do there, and what to leave alone.",
	})
	no := false
	srv.AddTool(&mcp.Tool{
		Name: "machines", Title: "Your machines", Description: "The computers you can use, whether each one is on, and what you may do there.",
		InputSchema: json.RawMessage(`{"type":"object"}`),
		Annotations: &mcp.ToolAnnotations{Title: "Your machines", ReadOnlyHint: true, DestructiveHint: &no, OpenWorldHint: &no},
	}, func(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return say(j.refresh(ctx, srv, known), false), nil
	})
	j.refresh(ctx, srv, known)
	return srv.Run(ctx, t)
}

// refresh asks every machine what its key allows, and offers the agent the
// tools that at least one of them has.
func (j *Join) refresh(ctx context.Context, srv *mcp.Server, known []*mcp.Tool) string {
	all := j.store.all()
	if len(all) == 0 {
		return "There are no machines here yet. Their person can add one by running: vmit mcp add ADDRESS"
	}
	lines := make([]string, len(all))
	var wg sync.WaitGroup
	for i, m := range all {
		wg.Go(func() {
			names, err := j.tools(ctx, m, j.store.token(m.ID))
			if err != nil {
				lines[i] = fmt.Sprintf("%s: can't be used right now. Trying %s, %s.", m.Name, m.URL, err)
				return
			}
			lines[i] = fmt.Sprintf("%s: ready. You may %s.", m.Name, allows(names))
			j.mu.Lock()
			j.offers[m.ID] = names
			j.mu.Unlock()
		})
	}
	wg.Wait()

	j.mu.Lock()
	defer j.mu.Unlock()
	var names, offered []string
	for _, m := range all {
		names = append(names, m.Name)
		offered = append(offered, j.offers[m.ID]...)
	}
	var on []*mcp.Tool
	var off []string
	shown := strings.Join(names, "\n")
	for _, t := range known {
		if slices.Contains(offered, t.Name) {
			on = append(on, forMachines(t, names))
			shown += "\n" + t.Name
		} else {
			off = append(off, t.Name)
		}
	}
	if shown != j.shown {
		j.shown = shown
		srv.RemoveTools(off...)
		for _, t := range on {
			srv.AddTool(t, j.forward)
		}
	}
	return strings.Join(lines, "\n")
}

// forMachines is the same tool with one more thing to fill in: which machine.
func forMachines(t *mcp.Tool, names []string) *mcp.Tool {
	var schema map[string]any
	raw, _ := json.Marshal(t.InputSchema)
	json.Unmarshal(raw, &schema)
	props, _ := schema["properties"].(map[string]any)
	if props == nil {
		props = map[string]any{}
	}
	props["machine"] = map[string]any{"type": "string", "enum": names, "description": "which computer"}
	need, _ := schema["required"].([]any)
	schema["properties"], schema["required"] = props, append([]any{"machine"}, need...)
	out := *t
	out.InputSchema = schema
	out.Description = strings.ReplaceAll(t.Description, "this computer", "that computer")
	return &out
}

func (j *Join) forward(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	args := map[string]json.RawMessage{}
	var name string
	if len(req.Params.Arguments) > 0 && json.Unmarshal(req.Params.Arguments, &args) != nil {
		return say("that request doesn't make sense", true), nil
	}
	json.Unmarshal(args["machine"], &name)
	delete(args, "machine")
	m, found := j.named(name)
	if !found {
		return say(fmt.Sprintf("there's no machine called %q; call machines to see which there are", name), true), nil
	}
	s, k, err := j.connect(ctx, m, j.store.token(m.ID))
	if err != nil {
		return say(fmt.Sprintf("couldn't use %s: %s", m.Name, err), true), nil
	}
	defer s.Close()
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: req.Params.Name, Arguments: args})
	if err != nil {
		if strings.Contains(err.Error(), "unknown tool") {
			return say(fmt.Sprintf("your key for %s doesn't allow that", m.Name), true), nil
		}
		return say(fmt.Sprintf("%s: %s", m.Name, k.better(err)), true), nil
	}
	// Words and pictures are all that vmit sends, so they're all that gets through.
	out := &mcp.CallToolResult{IsError: res.IsError, Content: []mcp.Content{}}
	for _, c := range res.Content {
		switch c := c.(type) {
		case *mcp.TextContent:
			out.Content = append(out.Content, &mcp.TextContent{Text: c.Text})
		case *mcp.ImageContent:
			out.Content = append(out.Content, &mcp.ImageContent{Data: c.Data, MIMEType: c.MIMEType})
		}
	}
	return out, nil
}

func say(s string, bad bool) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: bad, Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

// Patience is how long adding a machine may take altogether.
const Patience = 20 * time.Second
