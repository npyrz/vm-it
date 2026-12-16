# Contributing

Bug reports, fixes and old-hardware stories are all welcome. For something big, open an issue first so we can agree on it before you spend the time.

## Set up

You need Go 1.27 and Node 24. Then:

```sh
cd web && npm ci && npm run build && cd ..
go run ./cmd/vmit serve --data ./local
```

It prints an address and a setup code. `./local` is ignored by git. Set `VMIT_DRY_RUN=1` first if you'll be anywhere near the power buttons.

To work on the interface with instant reloads, leave that running and start `npm run dev` in `web`.

## Before you send it

```sh
gofmt -l cmd internal      # prints nothing when it's happy
go vet ./... && go test ./...
cd web && npm test && npm run build
```

CI runs the same on Windows, Linux and macOS, and then really installs vmit on each. That test is `cmd/vmit/install_test.go`; it won't run on your computer unless you ask it to.

## What makes a change easy to say yes to

- **It's tested where it could hurt someone.** Anything about signing in, paths, or what one machine can do to another needs a test that fails without your change.
- **It works on all three systems**, or says clearly that it doesn't.
- **It adds little.** A new dependency needs a good reason. After changing one, run `node scripts/licences.mjs`.
- **It talks like a person.** Messages say what happened and what to do next. "That folder is guarded", not "EPERM".
- **It looks right** in light and dark, and on a phone. Icons are 16×16 text drawings in `web/src/icons.tsx`.

Never put a real machine's name, address or files in a test, screenshot or issue.

## Releasing

Push a tag: `git tag v0.2.0 && git push origin v0.2.0`. GitHub builds everything and publishes it.
