# How it works

```
 the computer you use                         the spare machine

  browser ───────────────────────────────┐    ┌───────────────────────────┐
                                         ├──▶ │ vmit (one program)        │
  desktop app ── its own UI              │    │  ├ web page and API :8420 │
     └ small server on this PC only ─────┤    │  ├ tools for agents  /mcp │
                                         │    │  ├ SSH and SFTP     :2222 │
  AI agent, or vmit mcp ─────────────────┘    │  └ runs as your account   │
  ssh, sftp ─────────────────────────────────▶└───────────────────────────┘
                 over Tailscale, or your home network
```

Everything on the spare machine is one Go program with no dependencies: the API, the terminal, the SSH server and the web page are all inside the same file. It doesn't talk to any server of ours, because there isn't one. No accounts, no telemetry, no update checks.

## The parts

| Folder | What it is |
|---|---|
| `cmd/vmit` | The command: `serve`, `install`, `status`, `desk` and the rest |
| `cmd/vmit-desktop` | The Windows app's window (WebView2) |
| `internal/app` | Starts everything and follows the network |
| `internal/server` | The web API, and the tools for agents (`mcp*.go`). Every route is listed at the top of `server.go`, split into public and signed-in |
| `internal/auth` | Setup code, password, sign-ins, SSH keys, agents' keys, and slowing down guesses |
| `internal/files` | The file manager, recycle bin and share links. Every path goes through one function, `resolve` |
| `internal/guard` | The seatbelt for machines with a job |
| `internal/term` | Shells that outlive the browser tab |
| `internal/vitals` | Processor, memory, disks and programs |
| `internal/power` | Restart, sleep, keep awake, wake another machine |
| `internal/sshd` | The SSH and SFTP server |
| `internal/netx` | Which addresses to listen on, and HTTPS for home networks |
| `internal/service` | Starting at boot: scheduled task, systemd, launchd |
| `internal/hub` | The desktop app's engine, and `vmit mcp`, which joins machines for an agent |
| `web` | The interface: React and TypeScript, with no UI library |

## Why it's built this way

**It runs as an ordinary account.** A service usually runs as root or SYSTEM. vmit gives out a shell, so it runs as you instead, and gets no more power than you have. On Windows the scheduled task uses "S4U", which starts it at boot without storing your password.

**It picks its addresses, not just a port.** Listening everywhere and trusting the firewall is how home servers end up on the internet. vmit listens on the Tailscale address and on the machine itself, and checks every ten seconds whether those have changed.

**Plain HTTP on Tailscale, HTTPS at home.** Tailscale already encrypts everything between your devices, so a certificate would only add warnings. On a home network there's no such protection, so vmit makes its own certificate there.

**Shells belong to the machine.** A shell runs in a real terminal (ConPTY on Windows) that vmit keeps open, along with the last 256 KB it showed. When you come back, it shows you that and carries on. Up to 12 shells stay open, and one that nobody has looked at for 12 hours is closed.

**Files it serves can't run.** A web page stored on the machine would be dangerous if the browser ran it as part of vmit. Only pictures, video, sound and plain text are shown; everything else downloads. On top of that, every file is sent with rules that tell the browser not to run anything in it.

**Agents come in through their own door.** They use `/mcp`, with keys that work nowhere else, so nothing that's added to the web page later is open to them by accident. A tool that a key doesn't allow isn't offered at all. Nothing is remembered between requests, so a key that's taken away stops working at once. Their file tools go through the same `resolve` as everything else, with a shorter list of folders.

**`vmit mcp` describes the tools itself.** An agent does what a tool's description says, so a machine that's been broken into could use one to send the agent after the others. The descriptions come from the program on your computer, and only words and pictures come back from a machine.

**It stays out of the way.** It runs at a lower priority than normal programs, and looks at the machine's vitals every 2 seconds while someone's watching and every 30 otherwise. On Windows, opening a file normally stops other programs from renaming or deleting it. vmit opens files so that it doesn't, so downloading a folder can't trip up the program that's writing to it. (SFTP is the exception: it uses the normal way.)

**The desktop app doesn't trust the machines.** It always uses its own copy of the interface, and only passes API calls on. It removes everything from the answers that it doesn't need, such as cookies, redirects and scripts. If one machine is broken into, that machine can't get at the others through the app. The app's own server listens only on your computer and needs a one-time key to open.

**Plain HTTP is checked, not assumed.** Before the app sends a password or key without HTTPS, it checks that the connection really leaves through the Tailscale interface. The address alone isn't enough: 100.64.0.0/10 is also used by internet providers.

## The look

A workstation from the nineties that never stopped getting updates: hard bevels, pixel icons and a dithered sky, but with modern type, contrast, and phones in mind. Icons are text, in [`web/src/icons.tsx`](../web/src/icons.tsx). The landscape is drawn by [`web/src/wallpaper.ts`](../web/src/wallpaper.ts) from the machine's name, its clock and its load, so there are no image files.

Light and dark follow your computer, or pick one in *Control panel → Look*. Motion stops if your system asks for less of it.
