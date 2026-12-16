package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/term"

	"github.com/npyrz/vm-it/internal/app"
	"github.com/npyrz/vm-it/internal/config"
	"github.com/npyrz/vm-it/internal/hub"
)

const mcpUsage = `Gives an AI agent on this computer all your machines through one MCP server.

  vmit mcp add ADDRESS        add a machine; asks for the key you made for agents
      --name NAME             call it something else here
      --trust FINGERPRINT     accept the certificate it made for itself
  vmit mcp list               the machines in the list
  vmit mcp remove NAME        take one off the list
  vmit mcp                    the server itself, which the agent starts

To make a key, on the machine: Control panel, AI agents, or vmit agent add.

Guide: https://github.com/npyrz/vm-it/blob/main/docs/ai-agents.md
`

func join(args []string) error {
	do := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		do, args = args[0], args[1:]
	}
	what := ""
	if (do == "add" || do == "remove") && len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		what, args = args[0], args[1:]
	}
	f, data := flags("mcp")
	f.Usage = func() { fmt.Fprint(os.Stderr, mcpUsage) }
	var name, trust string
	if do == "add" {
		f.StringVar(&name, "name", "", "")
		f.StringVar(&trust, "trust", "", "")
	}
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() > 0 {
		return fmt.Errorf("%q wasn't expected there; a name with spaces needs quotes around it", f.Arg(0))
	}
	dir := *data
	if dir == "" {
		dir = config.DefaultDir()
	}
	dir, err := filepath.Abs(filepath.Join(dir, "mcp"))
	if err != nil {
		return err
	}
	j, err := hub.OpenJoin(dir, app.Version)
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	switch {
	case do == "" && interactive():
		// Somebody typed it, so there's no agent on the other end.
		fmt.Print(mcpUsage)
		return nil
	case do == "":
		err := j.Serve(ctx, &mcp.StdioTransport{})
		if ctx.Err() != nil {
			return nil
		}
		return err
	case do == "list":
		all := j.Machines()
		if len(all) == 0 {
			fmt.Println("No machines yet. Add one with: vmit mcp add ADDRESS")
		}
		for _, m := range all {
			fmt.Printf("%s  (%s)\n", m.Name, m.URL)
		}
		return nil
	case do == "remove" && what != "":
		if err := j.Remove(what); err != nil {
			return err
		}
		fmt.Println("It's off the list, and its key is gone from this computer. To make the key worthless everywhere, remove it on the machine too.")
		return nil
	case do == "add" && what != "":
		return addMachine(ctx, j, what, name, trust)
	}
	fmt.Print(mcpUsage)
	return flag.ErrHelp
}

func addMachine(ctx context.Context, j *hub.Join, address, name, trust string) error {
	found, cancel := context.WithTimeout(ctx, hub.Patience)
	defer cancel()
	m, err := j.Find(found, address, trust)
	if print, is := hub.Untrusted(err); is {
		return fmt.Errorf("this machine vouches for itself, which is normal on a home network. If you're on your own network, run this again with:\n\n  --trust %s", print)
	} else if err != nil {
		return err
	}
	if name != "" {
		m.Name = name
	}
	key, err := readKey(m.Name)
	if err != nil {
		return err
	}
	tried, cancel := context.WithTimeout(ctx, hub.Patience)
	defer cancel()
	can, err := j.Add(tried, m, key)
	if err != nil {
		return err
	}
	fmt.Printf("%s is on the list. Agents may %s there.\n", m.Name, can)
	if len(j.Machines()) == 1 {
		me, err := os.Executable()
		if err != nil {
			me = "vmit"
		}
		fmt.Printf("\nTo give Claude Code the list, run this once:\n\n  claude mcp add --scope user vmit -- \"%s\" mcp\n\nFor others: https://github.com/npyrz/vm-it/blob/main/docs/ai-agents.md\n", me)
	}
	return nil
}

// readKey asks for the key instead of taking it as an argument, which would
// leave it in the shell's history.
func readKey(name string) (string, error) {
	if !interactive() {
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if line = strings.TrimSpace(line); line == "" {
			return "", errors.New("the key was expected as input")
		}
		return line, nil
	}
	fmt.Printf("Key for agents on %s (it won't show): ", name)
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Println()
	return strings.TrimSpace(string(b)), err
}
