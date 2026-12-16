# Settings

Most settings are in the **Control panel** on the machine's desktop. They're all kept in one file, `config.json`:

| | |
|---|---|
| Windows | `%LOCALAPPDATA%\vmit\config.json` |
| Linux | `~/.config/vmit/config.json` |
| macOS | `~/Library/Application Support/vmit/config.json` |

After editing the file by hand, run `vmit restart`. If it has a mistake, vmit won't start and the log says why.

There are no secrets in it. The password (hashed), sign-ins, SSH keys and agents' keys (hashed) are in `state.json` next to it, which you should keep to yourself.

```json
{
  "name": "old-thinkpad",
  "port": 8420,
  "listen": ["local", "tailscale"],
  "terminal": true,
  "ssh": { "enabled": true, "port": 2222 },
  "files": { "roots": [], "shared": "/home/sam/Shared" },
  "guard": { "power": false, "processes": [], "paths": [] },
  "keepAwake": false
}
```

| Setting | Starts as | What it does |
|---|---|---|
| `name` | the computer's name | Shown everywhere, and decides the machine's colour and landscape |
| `port` | `8420` | Where the web page and API live. Run `vmit install` after changing it, so a firewall rule follows |
| `listen` | `["local", "tailscale"]` | Who can reach it. See below |
| `terminal` | `true` | `false` turns off shells, the built-in SSH, and commands from [agents](ai-agents.md). **Only changeable in this file** |
| `ssh.enabled` | `true` | The built-in SSH and SFTP server. It opens its port only once you've added a key |
| `ssh.port` | `2222` | |
| `files.roots` | `[]` | Limits Files, and agents, to these folders. Empty means everything the account can reach. **Only changeable in this file** |
| `files.shared` | empty | A shortcut called *Shared* in Files |
| `guard.power` | `false` | `true` blocks restart, shut down and sleep |
| `guard.processes` | `[]` | Programs that can't be ended, by name |
| `guard.paths` | `[]` | Folders that are read-only in Files |
| `keepAwake` | `false` | Stops the machine going to sleep by itself while vmit runs |

`terminal` and `files.roots` limit what someone signed in can do, so they can't be lifted from a browser. That takes the file, on the machine.

### listen

| Value | Means |
|---|---|
| `"local"` | Only the machine itself |
| `"tailscale"` | Your Tailscale network, whenever Tailscale is running |
| `"lan"` | Home-network addresses, over HTTPS. `vmit install --lan` sets this and opens the Windows firewall |
| an IP address | That address, over HTTPS unless it belongs to Tailscale |

vmit follows the network: when Tailscale starts or your Wi-Fi changes, it moves within ten seconds.

## Guards

Plenty of spare machines already do something: record, stream, back up. Guards keep vmit from getting in the way of that.

```json
"guard": {
  "power": true,
  "processes": ["recorder.exe", "ffmpeg"],
  "paths": ["C:\\Recordings"]
}
```

- Restart, shut down and sleep are refused.
- Those programs show a padlock and can't be ended.
- [Agents](ai-agents.md) are told about all of this, and can't change files there either.
- That folder and everything in it can be opened and downloaded, but not changed, moved or deleted. That includes going in through a shortcut or link.

A guard is a seatbelt, not a lock. It stops accidents in the app. Someone in a shell, or an agent that may run commands, can still do anything the account can. If that matters, set `terminal` to `false`, and `files.roots` to only the folders people need.

## Folders and addresses

The settings folder also holds `log.jsonl` (the logbook), `vmit.log` (messages, on Windows and macOS), `bin` (the recycle bin), and `tls.pem` (the certificate for home networks).

| To change | Do this |
|---|---|
| Where the settings folder is | `vmit install --data /some/folder`, and the same `--data` with `status`, `code` and `passwd`. Or set `VMIT_DATA` |
| To try power buttons without using them | Set the environment variable `VMIT_DRY_RUN=1` and run `vmit serve` |
