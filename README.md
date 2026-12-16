<h1>vm-it <img src="web/public/icon.svg" width="28" alt=""></h1>

Turn any spare laptop or PC into your own headless box. Install one small program on it, put it on a shelf, and open its desktop from your phone, your laptop or the desktop app: files, a shell, share links, and how it's doing.

[![CI](https://github.com/npyrz/vm-it/actions/workflows/ci.yml/badge.svg)](https://github.com/npyrz/vm-it/actions/workflows/ci.yml)

<p><a href="https://github.com/npyrz/vm-it/releases/download/v0.2.1/vmit-demo.mp4"><picture>
  <source media="(prefers-reduced-motion: reduce)" srcset="docs/images/desktop.png">
  <img src="docs/images/demo.webp" alt="A tour: opening an old ThinkPad from the list of machines, looking through its photos, sharing one with a link, running a command in its shell, checking its vitals, making a key for an AI agent and reading in the logbook what another one did">
</picture></a></p>

<sub>Made with sample machines. <a href="https://github.com/npyrz/vm-it/releases/download/v0.2.1/vmit-demo.mp4">Download the full-quality video</a> (2560×1600, 60 fps, 44 MB).</sub>

**It isn't a hypervisor.** Despite the name, vm-it doesn't create virtual machines or replace the system on the machine. It makes a real computer you already own feel like a VM you rent: always there, managed from somewhere else. Nothing gets wiped, and whatever the machine already does, it keeps doing.

## Get started

**1. On the spare machine**, install it.

Linux or macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/npyrz/vm-it/main/scripts/install.sh | sh
```

Windows 10 or 11, in a terminal opened with *Run as administrator*:

```powershell
irm https://raw.githubusercontent.com/npyrz/vm-it/main/scripts/install.ps1 | iex
```

(If that machine has Smart App Control on, [Windows may block it](docs/install.md#windows-wont-let-it-run).)

It starts at boot from now on, even when nobody signs in. At the end it prints an address and a setup code.

**2. Open the address**, type the code and choose a password.

**3. Reach it from elsewhere.** The easy and safe way is [Tailscale](https://tailscale.com/download) (free for personal use): install it on both computers and vmit finds it by itself. For your home network only, run `vmit install --lan` on the spare machine instead. Never forward its port on your router.

The [install guide](docs/install.md) covers laptops with the lid closed, really old hardware, updating and removing.

## What you get

- **Files.** Browse, upload (drag folders in), download (folders come as a zip), edit text, view pictures and video. Deleting goes to a recycle bin.
- **Shell.** A real terminal. Close the tab, come back on your phone, and it's still running what you left.
- **Share links.** Send someone a link to one file or folder. It ends when you say, or after one download.
- **SSH and SFTP** built in, for machines that don't have their own. Keys only.
- **Vitals and running programs.** Processor, memory, network, disks, battery, temperature.
- **Power.** Restart, shut down, sleep, keep awake, and wake it over the network.
- **Guards.** If the machine already has a job, mark its programs and folders as off limits, and block restarts, so you can't break it by accident.
- **AI agents.** Let Claude Code, Codex or T3 Code look after the machine over [MCP](docs/ai-agents.md). Each gets its own key, with only the folders and abilities you tick.
- **A logbook** of every sign-in, change and refused attempt.

Every machine gets its own colour and landscape, made from its name. The sky follows its clock, and more windows light up in the village when it's busy.

![An old ThinkPad's desktop in a browser: a file window, a shell and live vitals over a pixel-art sunset](docs/images/desktop.png)

<table><tr>
<td><img src="docs/images/phone-desktop.png" alt="The desktop on a phone" width="250"></td>
<td><img src="docs/images/phone-files.png" alt="Files on a phone, with a menu open" width="250"></td>
<td><img src="docs/images/phone-vitals.png" alt="Vitals on a phone" width="250"></td>
</tr></table>

## All your machines in one app

![The desktop app with four machines, one of them asleep](docs/images/app.png)

**Windows:** run this (no administrator needed), then look for vmit in the Start menu:

```powershell
irm https://raw.githubusercontent.com/npyrz/vm-it/main/scripts/desktop.ps1 | iex
```

Or download `vmit-desktop-windows-amd64.exe` from the [latest release](https://github.com/npyrz/vm-it/releases/latest). It isn't signed yet, so Windows may ask you to confirm: *More info*, then *Run anyway*. If your computer has Smart App Control on, [Windows may refuse to run it at all](docs/install.md#windows-wont-let-it-run).

**macOS and Linux:** run `vmit desk`. It opens the same app in a window of Chrome, Edge, Brave or Chromium, or in a browser tab.

The app asks for each machine's password once, to get a key of its own, and keeps that key in your system's credential store. You can take the key away from the machine's side at any time, under *Control panel → Signed in*.

## Is it safe?

It gives a shell to whoever signs in, so the defaults are strict. It listens only on the machine itself and on Tailscale until you say otherwise. First-time setup needs a code that only the machine can show. Guessing passwords gets slower with every try. It runs as your ordinary account, not as root or SYSTEM. Other websites can't use your signed-in browser against it.

[SECURITY.md](SECURITY.md) explains what it protects against, what it doesn't, and how to report a problem.

## What it runs on

| | Tested on every change | Should work |
|---|---|---|
| **Windows** | Windows Server (GitHub's runners) | Windows 10 and 11; 64-bit, ARM and 32-bit |
| **Linux** | Ubuntu | Anything with systemd; 64-bit, 32-bit (Pentium 4 or newer), ARM from the first Raspberry Pi |
| **macOS** | macOS on Apple silicon | macOS 13 or newer, Intel too |

"Tested" means a real install: it sets a password, saves a file, runs a shell, restarts, updates and uninstalls. The desktop app has been used on Windows 11.

Not tried by anyone yet: 32-bit and ARM Linux machines, Intel Macs, Windows on ARM, `vmit desk` on macOS and Linux, agents other than Claude Code and Codex, waking a real machine over the network, and actually restarting, shutting down or sleeping one (the tests start a Windows restart, then call it off). If you try one, [say how it went](https://github.com/npyrz/vm-it/issues).

## Commands

```
vmit install      set it up, or update it (--lan also lets your home network in)
vmit status       is it running, and where can I open it?
vmit code         show the code for first-time setup
vmit passwd       set a new password; signs everyone out, agents too
vmit agent        let an AI agent use this machine, within limits
vmit stop | start | restart
vmit uninstall    remove it
vmit serve        run it in this window instead of in the background
vmit desk         open all your machines in one place
vmit mcp          let an AI agent here use several of them
```

## Documentation

- [Install guide](docs/install.md): step by step, closed lids, very old machines, problems and fixes
- [Settings](docs/settings.md): everything in `config.json`, and guards
- [AI agents](docs/ai-agents.md): giving Claude Code, Codex or T3 Code a key, and what it can do with it
- [How it works](docs/how-it-works.md): the parts, and why they're built this way
- [Security](SECURITY.md) and [contributing](CONTRIBUTING.md)

## Build it yourself

You need [Go](https://go.dev/dl/) 1.27 and [Node](https://nodejs.org) 24.

```sh
git clone https://github.com/npyrz/vm-it && cd vm-it
(cd web && npm ci && npm run build)
go build ./cmd/vmit
./vmit serve
```

## Licence

[MIT](LICENSE). It's built on [other people's good work](web/public/licences.txt), including the fonts Departure Mono and IBM Plex Sans.
