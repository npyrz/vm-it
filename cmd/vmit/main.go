// Command vmit turns a spare computer into a headless box you manage from a
// browser or the desktop app.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/npyrz/vm-it/internal/app"
	"github.com/npyrz/vm-it/internal/auth"
	"github.com/npyrz/vm-it/internal/config"
	"github.com/npyrz/vm-it/internal/service"
)

const usage = `vmit turns a spare computer into a headless box you manage from a browser.

On the spare machine:
  vmit install      set it up to run in the background, starting at boot
  vmit status       is it running, and where can I open it?
  vmit code         show the code for first-time setup
  vmit passwd       set a new password (signs everyone out, agents too)
  vmit agent        let an AI agent use this machine, within limits
  vmit start | stop | restart
  vmit uninstall    remove it (your settings stay until you delete them)
  vmit serve        run it in this window instead

On the computer you use:
  vmit desk         open all your machines in one place
  vmit mcp          let an AI agent here use several of them

  vmit version

Guide: https://github.com/npyrz/vm-it
`

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		return
	}
	cmds := map[string]func([]string) error{
		"serve": serve, "install": install, "uninstall": uninstall, "status": status, "code": code, "passwd": passwd, "agent": agent,
		"start": start, "stop": stop, "restart": restart,
		"desk": desk, "mcp": join,
		"version": func([]string) error { fmt.Println("vmit", app.Version); return nil },
	}
	name := strings.TrimLeft(os.Args[1], "-")
	if name == "help" || name == "h" {
		fmt.Print(usage)
		return
	}
	cmd := cmds[name]
	if cmd == nil {
		fmt.Fprintf(os.Stderr, "vmit: there's no %q command\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
	if err := cmd(os.Args[2:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, "vmit:", err)
		os.Exit(1)
	}
}

func flags(name string) (*flag.FlagSet, *string) {
	f := flag.NewFlagSet("vmit "+name, flag.ContinueOnError)
	return f, f.String("data", "", "settings folder (default "+config.DefaultDir()+")")
}

// dataDir picks the settings folder: the flag, the installed service's, or the
// current user's.
func dataDir(flagged string) (string, error) {
	if flagged == "" {
		flagged = config.DefaultDir()
		// `sudo vmit code` should mean the service's settings, not root's.
		if d, found := serviceData(); found {
			flagged = d
		}
	}
	return filepath.Abs(flagged)
}

func serve(args []string) error {
	f, data := flags("serve")
	toFile := f.Bool("log", false, "write messages to vmit.log in the settings folder")
	if err := f.Parse(args); err != nil {
		return err
	}
	dir, err := dataDir(*data)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if *toFile {
		path := filepath.Join(dir, "vmit.log")
		if info, err := os.Stat(path); err == nil && info.Size() > 1<<20 {
			os.Rename(path, path+".old")
		}
		w, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer w.Close()
		slog.SetDefault(slog.New(slog.NewTextHandler(w, nil)))
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if !*toFile {
		if err := welcome(os.Stdout, dir); err != nil {
			return err
		}
	}
	return app.Run(ctx, dir)
}

// welcome says where to go next.
func welcome(w io.Writer, dir string) error {
	cfg, err := config.Open(dir)
	if err != nil {
		return err
	}
	secrets, err := auth.Open(dir)
	if err != nil {
		return err
	}
	c := cfg.Get()
	fmt.Fprintf(w, "\n  %s\n\n", c.DisplayName())
	for i, u := range app.URLs(c) {
		lead := "           "
		if i == 0 {
			lead = "  Open     "
		}
		where := ""
		switch {
		case strings.Contains(u, "//127."):
			where = "  (on this machine)"
		case strings.HasPrefix(u, "https://"):
			where = "  (home network; your browser will warn once)"
		default:
			where = "  (over Tailscale)"
		}
		fmt.Fprintln(w, lead+u+where)
	}
	if code := secrets.SetupCode(); code != "" {
		fmt.Fprintf(w, "  Code     %s  (needed once, to set a password)\n", code)
	}
	fmt.Fprintln(w)
	return nil
}

func interactive() bool { return term.IsTerminal(int(os.Stdin.Fd())) }

func install(args []string) error {
	f, data := flags("install")
	lan := f.Bool("lan", false, "also let your home network reach this machine (over HTTPS)")
	private := f.Bool("private", false, "only this machine and your Tailscale network (the default)")
	firewall := f.Bool("firewall", true, "Windows: add a firewall rule that lets vmit in")
	user := f.String("user", "", "Linux and macOS: account to run as (default: whoever ran sudo)")
	if err := f.Parse(args); err != nil {
		return err
	}
	dir := *data
	if dir == "" {
		var err error
		if dir, err = installData(*user); err != nil {
			return err
		}
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if !*lan && !*private && interactive() && !service.Installed() {
		fmt.Print("Who should be able to reach this machine?\n\n" +
			"  1  Only this machine and my Tailscale network (safest)\n" +
			"  2  My home network too\n\n" +
			"Pick 1 or 2 [1]: ")
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		*lan = strings.TrimSpace(line) == "2"
	}
	cfg, err := config.Open(dir)
	if err != nil {
		return err
	}
	if *lan != slices.Contains(cfg.Get().Listen, config.ListenLAN) && (*lan || *private) {
		if err := cfg.Update(func(c *config.Config) {
			c.Listen = slices.DeleteFunc(c.Listen, func(l string) bool { return l == config.ListenLAN })
			if *lan {
				c.Listen = append(c.Listen, config.ListenLAN)
			}
		}); err != nil {
			return err
		}
	}
	// Created now, so the code can be shown below.
	if _, err := auth.Open(dir); err != nil {
		return err
	}
	if err := handOver(dir, *user); err != nil {
		return err
	}
	c := cfg.Get()
	o := service.Options{Data: dir, User: *user, LAN: slices.Contains(c.Listen, config.ListenLAN), Port: c.Port, Firewall: *firewall}
	if c.SSH.Enabled {
		o.SSH = c.SSH.Port
	}
	if err := service.Install(o); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		if err := service.Start(); err != nil {
			return err
		}
	}
	if err := waitUp(c.Port); err != nil {
		if who := service.Blocked(); who != "" {
			return giveUp(who, c.Port, dir)
		}
		return fmt.Errorf("vmit is installed but isn't answering yet; look in %s", dir)
	}
	_ = os.Remove(service.PreviousPath())
	fmt.Println("vmit is installed and running. It will start by itself when this machine boots.")
	if err := welcome(os.Stdout, dir); err != nil {
		return err
	}
	if urls := app.URLs(c); len(urls) == 1 {
		fmt.Println("  Right now only this machine can open it. To reach it from elsewhere, either install Tailscale")
		fmt.Println("  on both computers (https://tailscale.com/download), or run: vmit install --lan")
		fmt.Println()
	}
	return nil
}

const blockedHelp = "https://github.com/npyrz/vm-it/blob/main/docs/install.md#windows-wont-let-it-run"

// giveUp undoes an install that Windows won't let run, so the machine isn't
// left trying again every minute. An update goes back to the version before.
func giveUp(who string, port int, dir string) error {
	if service.Restore() == nil && waitUp(port) == nil {
		return fmt.Errorf("%s won't let this version of vmit run, so the one you had is back and running.\nWhat you can do: %s", who, blockedHelp)
	}
	if err := service.Uninstall(); err != nil {
		return fmt.Errorf("%s won't let vmit run, and taking it off again failed: %w\nWhat you can do: %s", who, err, blockedHelp)
	}
	_ = os.Remove(service.BinaryPath())
	return fmt.Errorf("%s won't let vmit run, so it has been taken off again. Only its settings are left, in %s\nWhat you can do: %s", who, dir, blockedHelp)
}

func waitUp(port int) error {
	c := &http.Client{Timeout: time.Second}
	var err error
	for range 60 {
		var res *http.Response
		if res, err = c.Get(fmt.Sprintf("http://127.0.0.1:%d/api/hello", port)); err == nil {
			res.Body.Close()
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return err
}

func uninstall(args []string) error {
	f, data := flags("uninstall")
	if err := f.Parse(args); err != nil {
		return err
	}
	dir, err := dataDir(*data)
	if err != nil {
		return err
	}
	if err := service.Uninstall(); err != nil {
		return err
	}
	fmt.Printf("vmit won't start any more. Two things are left for you to delete if you don't want them:\n  %s\n  %s  (settings, recycle bin, log)\n", service.BinaryPath(), dir)
	return nil
}

func status(args []string) error {
	f, data := flags("status")
	if err := f.Parse(args); err != nil {
		return err
	}
	dir, err := dataDir(*data)
	if err != nil {
		return err
	}
	cfg, err := config.Open(dir)
	if err != nil {
		return err
	}
	c := &http.Client{Timeout: 2 * time.Second}
	res, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/api/hello", cfg.Get().Port))
	switch {
	case err == nil:
		res.Body.Close()
		fmt.Println("vmit is running.")
	case service.Installed():
		if who := service.Blocked(); who != "" {
			fmt.Printf("vmit is installed, but %s won't let it run. What you can do: %s\n", who, blockedHelp)
			break
		}
		fmt.Println("vmit is installed but isn't answering. Try: vmit restart")
	default:
		fmt.Println("vmit isn't running. Start it with: vmit install")
	}
	fmt.Println("Settings:", cfg.Path())
	return welcome(os.Stdout, dir)
}

func code(args []string) error {
	f, data := flags("code")
	if err := f.Parse(args); err != nil {
		return err
	}
	dir, err := dataDir(*data)
	if err != nil {
		return err
	}
	s, err := auth.Open(dir)
	if err != nil {
		return err
	}
	if c := s.SetupCode(); c != "" {
		fmt.Println(c)
		return nil
	}
	return errors.New("this machine is already set up; to choose a new password, run: vmit passwd")
}

func passwd(args []string) error {
	f, data := flags("passwd")
	if err := f.Parse(args); err != nil {
		return err
	}
	dir, err := dataDir(*data)
	if err != nil {
		return err
	}
	s, err := auth.Open(dir)
	if err != nil {
		return err
	}
	pw, err := askPassword()
	if err != nil {
		return err
	}
	if err := s.SetPassword(pw); err != nil {
		return err
	}
	if err := handOver(dir, ""); err != nil {
		return err
	}
	fmt.Println("New password set. Everyone who was signed in has been signed out, and keys for AI agents have ended.")
	return nil
}

// askPassword reads a password twice without showing it, or once from a pipe.
func askPassword() (string, error) {
	if !interactive() {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	ask := func(prompt string) (string, error) {
		fmt.Print(prompt)
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Println()
		return string(b), err
	}
	a, err := ask(fmt.Sprintf("New password (at least %d characters): ", auth.MinPassword))
	if err != nil {
		return "", err
	}
	b, err := ask("Same again: ")
	if err != nil {
		return "", err
	}
	if a != b {
		return "", errors.New("those didn't match")
	}
	return a, nil
}

func start([]string) error { return service.Start() }
func stop([]string) error  { return service.Stop() }

func restart([]string) error {
	_ = service.Stop()
	time.Sleep(time.Second)
	return service.Start()
}
