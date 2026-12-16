# Install guide

vmit has two sides. The **spare machine** runs it in the background. The **computer you use** opens it in a browser, or in the [desktop app](../README.md#all-your-machines-in-one-app).

- [Windows](#windows)
- [Linux](#linux)
- [macOS](#macos)
- [Reaching it from elsewhere](#reaching-it-from-elsewhere)
- [Laptops: closing the lid](#laptops-closing-the-lid)
- [Waking it over the network](#waking-it-over-the-network)
- [Really old machines](#really-old-machines)
- [Updating](#updating)
- [Removing](#removing)
- [Windows won't let it run](#windows-wont-let-it-run)
- [When something's wrong](#when-somethings-wrong)

## Windows

1. Sign in to the account vmit should run as. It can see and do what that account can.
2. Right-click the Start button and choose *Terminal (Admin)* or *PowerShell (Admin)*.
3. Run:

   ```powershell
   irm https://raw.githubusercontent.com/npyrz/vm-it/main/scripts/install.ps1 | iex
   ```

What that changes on the machine:

- It puts `vmit.exe` in `%LOCALAPPDATA%\Programs\vmit` and settings in `%LOCALAPPDATA%\vmit`.
- It adds a scheduled task called `vmit` that starts at boot, as your account, without administrator rights and without storing your password.
- It adds one firewall rule called `vmit` that lets in Tailscale addresses. With `--lan`, also your home network.

To choose options with the one-line installer, set them first: `$env:VMIT_ARGS = '--lan'`.

If the machine has Smart App Control on, [read this first](#windows-wont-let-it-run).

<details><summary>Installing by hand</summary>

Download `vmit-windows-amd64.exe` from the [latest release](https://github.com/npyrz/vm-it/releases/latest), then in an administrator terminal run `.\vmit-windows-amd64.exe install`. `SHA256SUMS` in the release has the checksum: compare it with `Get-FileHash .\vmit-windows-amd64.exe`.
</details>

## Linux

Run this as the account vmit should use. It asks for your `sudo` password to add the service.

```sh
curl -fsSL https://raw.githubusercontent.com/npyrz/vm-it/main/scripts/install.sh | sh
```

What that changes on the machine:

- It puts `vmit` in `/usr/local/bin` and settings in `~/.config/vmit`.
- It adds a systemd service at `/etc/systemd/system/vmit.service`, which runs as your account.

It leaves the firewall alone. If you use `ufw`, let Tailscale in with `sudo ufw allow in on tailscale0 to any port 8420 proto tcp`.

Options go after `sh -s --`, for example `... | sh -s -- --lan`. If you're logged in as root, say which account to use: `--user sam`.

**Restart, shut down and sleep** need permission on Linux, because vmit isn't root. Most desktop systems allow it only for someone sitting at the machine. To let your account do it from anywhere, put this in `/etc/polkit-1/rules.d/50-vmit.rules`, with your account's name:

```js
polkit.addRule(function (action, subject) {
  if (subject.user == "sam" && /^org\.freedesktop\.login1\.(reboot|power-off|suspend)/.test(action.id)) return polkit.Result.YES;
});
```

## macOS

The same command as Linux. Settings go to `~/Library/Application Support/vmit`, and the service is `/Library/LaunchDaemons/io.github.npyrz.vmit.plist`.

macOS keeps Desktop, Documents, Downloads and external drives away from background programs. If Files can't open them, go to *System Settings → Privacy & Security → Full Disk Access*, press **+**, press ⌘⇧G, and add `/usr/local/bin/vmit`.

**Restart and shut down** only work while someone is signed in at the Mac, and macOS may ask there for permission the first time. From a shell, `sudo shutdown -r now` always works.

If FileVault is on, nothing can start after a reboot until someone types the password at the machine.

## Reaching it from elsewhere

**Tailscale (recommended).** Install [Tailscale](https://tailscale.com/download) on the spare machine and on the computer or phone you use, and sign in to the same account on both. vmit notices within ten seconds; there's nothing to set up. `vmit status` shows the address. Traffic is encrypted from end to end and works from anywhere, with nothing open to the internet.

On the spare machine, tell Tailscale not to sign out: in its [admin console](https://login.tailscale.com/admin/machines), choose the machine and *Disable key expiry*.

**Home network.** Run `vmit install --lan` on the spare machine. It serves HTTPS with a certificate it makes for itself, so browsers show a warning the first time. That's expected on your own network. The desktop app remembers the certificate and refuses if it ever changes.

**Not recommended: the open internet.** Don't forward vmit's port on your router. A password is a thin wall to put in front of a shell. Use Tailscale.

## Laptops: closing the lid

Most laptops sleep when the lid closes, and a sleeping machine can't answer.

**Windows**, in an administrator terminal. The first line is for when it's plugged in:

```powershell
powercfg /setacvalueindex scheme_current sub_buttons lidaction 0
powercfg /setactive scheme_current
```

**Linux**:

```sh
sudo mkdir -p /etc/systemd/logind.conf.d
printf '[Login]\nHandleLidSwitch=ignore\nHandleLidSwitchExternalPower=ignore\n' | sudo tee /etc/systemd/logind.conf.d/lid.conf
sudo systemctl restart systemd-logind
```

Restarting `systemd-logind` can end a desktop session on some systems, so save your work first, or reboot instead.

**macOS**: `sudo pmset -a disablesleep 1`. Use `0` to undo it.

Then turn on *Control panel → This machine → Keep it awake*, so it doesn't fall asleep by itself either.

Give it some air: a closed laptop in a drawer gets hot. An old battery that's always charging can swell. If the lid or touchpad starts to bulge, unplug it and have the battery removed.

## Waking it over the network

A machine that's asleep or off can be woken by another one on the same network (Wake-on-LAN). The desktop app does this: choose *Wake up* in the machine's **…** menu. It calls from your computer and from every other vmit machine that's on, so one machine left running at home can wake the rest while you're away.

The sleeping machine has to be listening for it. Use a network cable if you can, since Wi-Fi rarely works for this. Turn on *Wake on LAN* or *Power on by PCI-E* in its BIOS. On Windows, also turn off *Fast Startup* under *Power Options → Choose what the power buttons do*.

## Really old machines

vmit itself needs very little: about 20 MB of disk, and typically 30 to 60 MB of memory. The system under it is the real limit.

| The machine | What to do |
|---|---|
| Runs Windows 10 or 11 | Just install vmit |
| Windows 7, 8, Vista or XP | Put a light Linux on it first, such as [Debian](https://www.debian.org) with Xfce, or [Linux Mint](https://linuxmint.com). That does replace Windows, so copy your files off before you start |
| 32-bit processor (about 2001 to 2007) | Debian 12 is the last Debian with a 32-bit installer, and gets security fixes until mid-2028. The processor must be a Pentium 4 or newer |
| Runs a Linux without systemd, such as antiX | Run `vmit serve` from the system's own startup; `vmit install` can't do it there |
| A Mac that can't run macOS 13 | Linux works well on most Intel Macs |
| Raspberry Pi, any model | Raspberry Pi OS Lite |

## Updating

Run the same install command again. It replaces the program and keeps your settings, password and sign-ins. Open shells end.

## Removing

```sh
vmit uninstall        # with sudo on Linux and macOS; as administrator on Windows
```

That removes the service and the firewall rule, and tells you where the program and your settings are, in case you want to delete those too. The settings folder also holds vmit's recycle bin, so look in there first.

## Windows won't let it run

vmit isn't signed with a certificate that Windows recognises yet. That matters on machines with **Smart App Control** on, a Windows 11 setting that blocks programs Windows doesn't know. You'll find it under *Windows Security → App & browser control → Smart App Control*. It can let you run the installer and still block vmit when it starts in the background. If that happens, the installer takes vmit off again and says so; only the settings folder is left.

You can't make an exception for one program ([Microsoft's FAQ](https://support.microsoft.com/windows/smart-app-control-faq-285ea03d-fa88-4d56-882e-6698afdb7003)). So the choice is:

- **Leave it on**, and don't use vmit on that machine for now.
- **Turn it off**, and install again. This takes away a layer of protection from the whole machine, not just for vmit. On some versions of Windows you can't turn it back on without resetting Windows, so read what the switch says first.

If it was a company policy or your antivirus instead, the message says that. Ask whoever manages the machine, or check the download against `SHA256SUMS` and allow it in your antivirus.

## When something's wrong

**Where's `vmit` on Windows?** It isn't on the path. Use `& "$env:LOCALAPPDATA\Programs\vmit\vmit.exe" status`.

**I can't open the address.** Run `vmit status` on the machine. If it isn't answering, look at the log: `%LOCALAPPDATA%\vmit\vmit.log` on Windows, `journalctl -u vmit` on Linux, `~/Library/Application Support/vmit/vmit.log` on macOS. If it's running, check that both computers are signed in to the same Tailscale account, or that you installed with `--lan`.

**I forgot the password.** Run `vmit passwd` on the machine, with `sudo` on Linux and macOS.

**It says "too many tries".** Wait as long as it says. Restarting vmit clears it.

**The desktop app says the certificate changed.** If you reinstalled vmit or deleted its settings, that's why: remove the machine from the app and add it again. If you didn't, something else may be answering at that address. Don't type your password.

**A port is already in use.** Change `port` in [`config.json`](settings.md) and run `vmit install` again, so the firewall rule follows.

Still stuck? [Open an issue](https://github.com/npyrz/vm-it/issues) with the output of `vmit version` and the end of the log. Check them for names and addresses you'd rather not share.
