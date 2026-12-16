package main

import (
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/npyrz/vm-it/internal/app"
	"github.com/npyrz/vm-it/internal/auth"
	"github.com/npyrz/vm-it/internal/config"
	"github.com/npyrz/vm-it/internal/files"
	"github.com/npyrz/vm-it/internal/server"
)

const agentUsage = `Lets an AI agent, such as Claude Code or Codex, use this machine within limits.

  vmit agent                  who has a key
  vmit agent add NAME ...     make a key
      --folder DIR            a folder it may open; say it again for more
      --all-folders           or everything this account can open
      --change                it may also change files there
      --run                   it may also run commands, which nothing limits
  vmit agent remove NAME      take its key away

Guide: https://github.com/npyrz/vm-it/blob/main/docs/ai-agents.md
`

// agent manages keys for agents. Whoever can run this can change vmit's files
// anyway, so unlike the web page it doesn't ask for the password.
func agent(args []string) error {
	do := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		do, args = args[0], args[1:]
	}
	name := ""
	if do != "list" && len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name, args = args[0], args[1:]
	}
	f, data := flags("agent")
	f.Usage = func() { fmt.Print(agentUsage) }
	a := auth.Agent{Label: name}
	if do == "add" {
		f.Func("folder", "", func(d string) error { a.Folders = append(a.Folders, d); return nil })
		f.BoolVar(&a.All, "all-folders", false, "")
		f.BoolVar(&a.Change, "change", false, "")
		f.BoolVar(&a.Run, "run", false, "")
	}
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() > 0 {
		return fmt.Errorf("%q wasn't expected there; a name with spaces needs quotes around it", f.Arg(0))
	}
	dir, err := dataDir(*data)
	if err != nil {
		return err
	}
	cfg, err := config.Open(dir)
	if err != nil {
		return err
	}
	keys, err := auth.Open(dir)
	if err != nil {
		return err
	}
	switch do {
	case "list":
		list := keys.Agents()
		if len(list) == 0 {
			fmt.Println("No agent has a key to this machine. To make one, see: vmit agent --help")
		}
		for _, a := range list {
			used := "never used"
			if !a.Used.IsZero() {
				used = "last used " + a.Used.Local().Format("2 Jan 2006, 15:04")
			}
			fmt.Printf("%s  (%s)\n  %s\n", a.Label, used, allows(a))
		}
		return nil
	case "add":
		if a.All && len(a.Folders) > 0 {
			return errors.New("pick either --folder or --all-folders")
		}
		if !a.All && len(a.Folders) == 0 {
			return errors.New("say what it may open, with --folder DIR or --all-folders")
		}
		s := server.Server{Cfg: cfg, Files: files.New(cfg, dir)}
		if a, err = s.NewAgent(a); err != nil {
			return err
		}
		key, a, err := keys.AddAgent(a)
		if err != nil {
			return err
		}
		if err := handOver(dir, ""); err != nil {
			return err
		}
		return introduce(key, a, cfg.Get())
	case "remove":
		for _, a := range keys.Agents() {
			if strings.EqualFold(a.Label, name) {
				if err := keys.RemoveAgent(a.ID); err != nil {
					return err
				}
				fmt.Printf("%s can't use this machine any more.\n", a.Label)
				return handOver(dir, "")
			}
		}
		return fmt.Errorf("there's no agent called %q", name)
	}
	fmt.Print(agentUsage)
	return flag.ErrHelp
}

func allows(a auth.Agent) string {
	out := "can open " + strings.Join(a.Folders, ", ")
	if a.All {
		out = "can open every folder this account can"
	}
	if a.Change {
		out += ", change files there"
	}
	if a.Run {
		out += ", run commands"
	}
	return out
}

func introduce(key string, a auth.Agent, c config.Config) error {
	url := ""
	for _, u := range app.URLs(c) {
		// Tailscale if there is any; then this machine itself. Agents won't
		// accept the certificate vmit makes for a home network.
		if strings.HasPrefix(u, "http://") && (url == "" || strings.Contains(url, "//127.") || strings.Contains(url, "[")) {
			url = u + "/mcp"
		}
	}
	fmt.Printf("%s %s.\n\nIts key, which is shown only this once:\n\n  %s\n\n", a.Label, allows(a), key)
	if url == "" {
		fmt.Println("Agents need to reach this machine over Tailscale, which it isn't using yet: https://tailscale.com/download")
		return nil
	}
	fmt.Printf("Address: %s\n\nFor Claude Code, run this on your computer:\n\n  claude mcp add --transport http %s %s --header \"Authorization: Bearer %s\"\n\n"+
		"For others: https://github.com/npyrz/vm-it/blob/main/docs/ai-agents.md\n", url, slug(c.DisplayName()), url, key)
	return nil
}

// slug makes a name that agents accept for a server.
func slug(s string) string {
	s = strings.Trim(strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, strings.ToLower(s)), "-")
	if s == "" {
		return "vmit"
	}
	return s
}
