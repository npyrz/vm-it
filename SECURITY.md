# Security

vmit gives a shell, and all your files, to whoever signs in. Please treat its password like the password of the computer itself.

## Reporting a problem

Please don't open a public issue for a security problem. Use [**Report a vulnerability**](https://github.com/npyrz/vm-it/security/advisories/new) on GitHub, which only the maintainer can see. Say what you did and what happened. You'll get an answer there, and credit in the fix if you want it.

Only the newest release gets fixes.

## What it does to protect you

- **Reach.** It listens on the machine itself and on Tailscale. Your home network has to be turned on. There's no cloud service in between.
- **First-time setup** needs a code that's only shown on the machine, so someone who finds the page first can't claim it.
- **Passwords** need 10 characters, are stored as argon2id hashes, and wrong guesses have to wait longer each time, up to 15 minutes.
- **Sign-ins** last 14 days, are kept as hashes, and can be ended one by one. Ending one also closes its shells. A new password ends them all, and the keys of agents.
- **Other websites** can't use your signed-in browser. Cookies are strict and unreadable by scripts, and changes and shells are refused unless they come from vmit's own page.
- **Files** from the machine never run as web pages inside vmit.
- **Share links** are long random addresses for one file or folder. They can't reach anything else and can be limited by time and to one download.
- **AI agents** get keys of their own, with only the folders you choose, and changing files and running commands off until you turn them on. An agent's key doesn't work anywhere else in vmit, and nobody's sign-in works for agents. They never get vmit's own folder. See [AI agents](docs/ai-agents.md).
- **SSH** accepts keys only, and doesn't forward ports.
- **The desktop app** keeps its keys in the system's credential store, remembers each machine's certificate, and keeps machines apart from each other.
- **Least power.** It runs as an ordinary account, never as root or SYSTEM.

## What it doesn't protect against

- **Someone with your password.** There's no second factor. Tailscale adds one if your Tailscale account has it.
- **Other programs running as the same account** on the machine. They can read vmit's settings, as they can read everything else of yours.
- **Someone who gets past a guard with a shell.** Guards stop accidents, not people. See [Guards](docs/settings.md#guards).
- **An agent you let run commands**, or change files in a folder with scripts or startup files in it. Treat it as if it had your account. Agents can also be misled by what they read.
- **The open internet.** It isn't meant to have its port forwarded, and it hasn't had an outside security audit.
- **Trusting the wrong certificate.** On a home network, the first visit relies on you being on your own network.

## Checking a download

Every release has `SHA256SUMS`, which the install scripts check. The files are built by GitHub from this repository, with a signed record of it:

```sh
gh attestation verify vmit-linux-amd64 --repo npyrz/vm-it
```
