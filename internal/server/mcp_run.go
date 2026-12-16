package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/npyrz/vm-it/internal/term"
)

const (
	maxRuns    = 6 // commands at the same time, from all agents together
	usualRun   = 60 * time.Second
	longestRun = 10 * time.Minute
	keepHead   = 16 << 10 // of what a command prints, the start and the end
	keepTail   = 48 << 10
)

func shellName() string {
	shell, _ := term.Shell()
	return strings.TrimSuffix(filepath.Base(shell), ".exe")
}

func (a *agent) runTools(srv *mcp.Server, shell string) {
	yes := true
	addTool(a, srv, &mcp.Tool{Name: "run_command", Title: "Run a command",
		Description: fmt.Sprintf("Runs a command in %s on this computer and returns what it prints. There's no terminal, so it can't answer questions. "+
			"It's stopped after %d seconds unless you set seconds. Guards aren't checked here: see machine_info for what to leave alone.", shell, int(usualRun.Seconds())),
		Annotations: &mcp.ToolAnnotations{Title: "Run a command", DestructiveHint: &yes, OpenWorldHint: &yes},
	}, a.runCommand)
}

type runIn struct {
	Command string `json:"command" jsonschema:"the command, as you would type it in that shell"`
	Folder  string `json:"folder,omitempty" jsonschema:"full path of the folder to run it in; the home folder if left out"`
	Seconds int    `json:"seconds,omitempty" jsonschema:"how long it may take, up to 600"`
}

func (a *agent) runCommand(ctx context.Context, in runIn) (*mcp.CallToolResult, error) {
	if strings.TrimSpace(in.Command) == "" {
		return nil, errors.New("there's no command")
	}
	dir := term.Home()
	if in.Folder != "" {
		info, err := os.Stat(in.Folder)
		if err != nil {
			return nil, err
		}
		if !filepath.IsAbs(in.Folder) || !info.IsDir() {
			return nil, errors.New("the folder has to be the full path of a folder")
		}
		dir = in.Folder
	}
	select {
	case a.s.runs <- struct{}{}:
		defer func() { <-a.s.runs }()
	default:
		return nil, fmt.Errorf("%d commands from agents are running already; wait for one to finish", maxRuns)
	}
	most := usualRun
	if in.Seconds > 0 {
		most = min(time.Duration(in.Seconds)*time.Second, longestRun)
	}
	ctx, cancel := context.WithTimeout(ctx, most)
	defer cancel()
	// An agent that hangs up has changed its mind, or its person has.
	defer context.AfterFunc(a.gone, cancel)()
	// Taking a key away also stops what it's doing.
	revoked := false
	var wg sync.WaitGroup
	wg.Go(func() {
		t := time.NewTicker(recheck)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if !a.s.Auth.HasAgent(a.ID) {
					revoked = true
					cancel()
					return
				}
			}
		}
	})

	a.did("ran a command", short(in.Command))
	var out clipped
	began := time.Now()
	code, left, err := term.Run(ctx, in.Command, dir, &out)
	took := time.Since(began).Round(100 * time.Millisecond)
	ended := ctx.Err()
	cancel()
	wg.Wait()
	if err != nil {
		return nil, err
	}
	note := fmt.Sprintf("Exit code %d, after %s.", code, took)
	switch {
	case revoked:
		note = "Stopped, because this key was taken away."
	case errors.Is(ended, context.DeadlineExceeded):
		note = fmt.Sprintf("Stopped after %s, with everything it started. Set seconds if it needs longer, up to %d.", most, int(longestRun.Seconds()))
	case left:
		note += " Something it started is still running."
	}
	return text(out.String(), note), nil
}

// short fits a command on one line of the logbook.
func short(s string) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > 300 {
		return string(r[:300]) + "…"
	}
	return string(r)
}

// clipped keeps the start and the end of what's written to it.
type clipped struct {
	mu         sync.Mutex
	head, tail []byte
	lost       int
}

func (c *clipped) Write(b []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := len(b)
	if room := keepHead - len(c.head); room > 0 {
		k := min(room, len(b))
		c.head, b = append(c.head, b[:k]...), b[k:]
	}
	c.tail = append(c.tail, b...)
	if over := len(c.tail) - keepTail; over > 0 {
		c.lost += over
		c.tail = append(c.tail[:0], c.tail[over:]...)
	}
	return n, nil
}

func (c *clipped) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lost == 0 {
		return string(c.head) + string(c.tail)
	}
	return fmt.Sprintf("%s\n\n[%s left out here]\n\n%s", c.head, human(int64(c.lost)), c.tail)
}
