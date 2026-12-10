# ADR 0202: The desktop app is a Wails application in `garam-desktop/`, with a Go core and two clients that never meet

> Status: accepted; superseded in part by
> [ADR-0211](./0211-the-desktop-app-requires-interface-12-0-1-or-later-and-0-2-to-stop-a-bot-after-its-task.md)
> (decision 7's interface 12 bullet), by
> [ADR-0212](./0212-the-desktop-packages-recommend-the-daemons-and-the-connectors-packages-and-do-not-depend-on-them.md)
> (decision 8's dependency on the daemon's and the connector's
> packages), by
> [ADR-0216](./0216-the-desktop-apps-linux-artifacts-include-an-arch-package.md)
> (decision 8's artifact list), and by
> [ADR-0219](./0219-the-first-release-is-a-local-hub-in-the-desktop-core-that-treats-bots-and-the-owner-as-participants.md)
> (decision 6, for the local hub's records and connector tokens); every
> other decision stands
> Date: 2026-11-29

Drafted for #2128, which reserves this number (comment 7256421436).
The direction is the owner's of 2026-11-29, in
[discussion 6, comment 19996127](https://github.com/garamsh/discussions/discussions/6#discussioncomment-19996127)
(item 1) and
[comment 19996087](https://github.com/garamsh/discussions/discussions/6#discussioncomment-19996087).
garam is read at `0e8134fa92867a3718c86960a9bc81776a14f5e3`, and
garam-bot at `386e8abc2f87bc1f6f4f306dc16051686016c796`; a claim below
that names no revision holds for them.

## Context

- **The app is garam's, the engine is not.** garam-bot's ADR 0039
  (decision 4) and ADR 0053, and garam-bot's `bot-system.md` §The PC
  daemon and the PC app, put the PC app in this repository, changed
  with the console, and `garam-bot daemon` in garam-bot. The app
  reaches the daemon only through interface 12, the daemon's local API
  (`api/daemon/v1alpha1/` in garam-bot): HTTP/1.1 and JSON on a Unix
  socket, `SpecRelease` 0.1.0 (VER-1), no token (T-5), the path found
  by T-2.
- **The app has two paths.** The PC's own place goes through
  interface 12. The whole account goes through garam's public API with
  the person's device-grant session
  ([ADR-0120](./0120-a-person-signs-the-cli-in-by-the-device-grant-and-holds-a-server-side-session-as-a-bearer.md)).
  It holds no bot's token and never reaches a workspace, a bot process
  or a remote place.
- **What this repository already has.**
  - Go modules joined by `go.work`, and a Go client of the public API
    generated into `lib/platform-sdk-go/`.
  - The device grant, written in Go in `garam-cli/internal/session/`,
    which a package outside `garam-cli/` cannot import.
  - A web console in TypeScript and React on `lib/design/`, a library
    that lists `next` as a peer dependency
    (`lib/design/package.json`).
- **What garam-bot publishes for a client of interface 12.** A Go
  module, `github.com/garamsh/garam-bot/api`, holding the types, the
  socket helper and a client suite
  (`api/daemon/v1alpha1/conformance/client`) that a client passes by
  implementing a Go interface, `Client`, and calling `Run`, against a
  scripted daemon and a reference daemon
  (`api/daemon/v1alpha1/reference/cmd/daemon-reference`). The newest
  `api/v*` tag in garam-bot is `api/v0.8.0`, and no tag holds
  interface 12: `git tag --contains` that commit listed no tag.
- **The webview toolkits' versions.** The Go module proxy's `@latest`
  answered `v2.17.1` for `github.com/wailsapp/wails/v2` and `v3.1.0`
  for `.../v3` on 2026-11-29; `go list -m -versions` for v3 ends in
  nightlies.
- **Design is not decided here.** Screens, layout and styling go to
  the Designer; the app uses the console's components where it needs
  any.

## Decision

1. **The app is `garam-desktop/`, a Go module in `go.work` and an
   executable unit named `<service>-<surface>`
   ([ADR-0132](./0132-a-root-folder-is-an-executable-unit-named-service-surface-and-code-libraries-sit-under-lib.md)),
   beside `garam-cli/`.** It has one product name, and `garam` stays
   the CLI. Its web front end is a pnpm package inside it,
   `garam-desktop/frontend/`, listed in `pnpm-workspace.yaml`.
2. **The toolkit is Wails v3: a Go core and the system's web view
   (WebKitGTK on Linux), with a TypeScript and React front end built
   by Vite.** Wails is pinned to an exact tag in `go.mod`.
   - The core holds every credential and every socket. The page calls
     the core's bound methods and holds no token, no socket path and
     no address of garam.
   - The front end imports `lib/design/` for any component it needs.
     Where `lib/design/` cannot be built outside Next.js, the change
     that makes it buildable is a change to `lib/design/` and not a
     copy of a component into the app.
3. **Rejected toolkits.**
   - **Tauri.** The core would be Rust, so both clients would be
     written again in a language that cannot import garam-bot's Go
     types, cannot run its Go client suite, and cannot import
     `lib/platform-sdk-go/`.
   - **Electron.** One language end to end, but a client of interface
     12 would be written in TypeScript and could not run the Go client
     suite, and the package carries a Chromium and a Node of its own.
   - **A native toolkit (GTK, Qt).** The screens change with the
     console and go to a Designer who works in the console's design
     system; a native toolkit would hold a second implementation of
     every component.
   - **The console itself, opened in a browser.** The app talks to a
     Unix socket and signs in by a device grant of its own; a page
     served from `console.garam.sh` can do neither.
4. **The two paths are two Go packages that import neither each
   other nor the other's module.**
   - `garam-desktop/internal/place/` is the client of interface 12. It
     imports `github.com/garamsh/garam-bot/api` and the standard
     library, and passes that module's client suite. It finds the
     socket as T-2 says: `/run/garam-bot-daemon/api.sock`, or the path
     in `GARAM_BOT_DAEMON_SOCKET`, which is how the suite names its
     scripted daemon. It reads `GET /daemon/versions` before any other
     call and reports a release it does not support as unsupported,
     naming both releases (VER-3), and never as the daemon being down.
   - `garam-desktop/internal/account/` is the client of garam's public
     API. It imports `lib/platform-sdk-go/` and the sign-in library
     (decision 5), and nothing of garam-bot.
   - The page sees them as two bound services with their own types.
     A screen shows both and shares no object between them.
   - The one act that needs both, registering the PC, is one function
     in `garam-desktop/internal/registration/`. It asks `account` for
     the place's one-time token and posts it to `place` as a
     registration. The token lives in memory only, for that call:
     never in the page, a file or a log (CLI-7).
   - A test fails the build when `place` imports `account`'s packages
     or the reverse.
5. **The device grant moves out of `garam-cli/internal/session/` into
   a library under `lib/`, and `garam-desktop/` and `garam-cli/` both
   link it.** A session is a session
   ([ADR-0120](./0120-a-person-signs-the-cli-in-by-the-device-grant-and-holds-a-server-side-session-as-a-bearer.md)
   decision 3), so the app signs in as the CLI does and is listed
   among the person's sessions. The app keeps its tokens in its own
   owner-only file, `$XDG_CONFIG_HOME/garam/desktop/credentials`
   (default `~/.config/garam/desktop/credentials`, `0600` in a `0700`
   directory), so signing the app out does not sign the CLI out.
6. **What the app must not hold.**
   - No bot's token, and no key of the place's connector.
   - No call to a workspace, a bot process, a model gateway, or a
     place other than the PC's own daemon. A remote place is shown
     from what garam's public API says of it.
   - No copy of the daemon's state outside the process's memory, and
     no daemon behaviour reimplemented beside the daemon.
   - No API of garam's other than the public one the console and the
     CLI call.
7. **The releases it requires.**
   - **Interface 12:** `v1alpha1` at a `SpecRelease` whose major and
     minor equal 0.1 (VER-3 compares those alone). The Go pin in
     `go.mod` is the first `api/v*` tag of garam-bot that holds
     interface 12, or until one exists the pseudo-version of
     `386e8abc2f87bc1f6f4f306dc16051686016c796` or a later commit
     whose suite the app passes. Moving the pin is an ordinary change
     of the app.
   - **garam's public API:** the one `platform/api/openapi.yaml`
     describes at the commit `lib/platform-sdk-go/` was generated
     from, which is the commit the app is released at. The browser
     API promises nothing across versions
     ([ADR-0049](./0049-neither-published-specification-promises-anything-across-versions.md)),
     so the app is built, tagged and published with garam, and
     requires the garam release of its own tag. A server of another
     release is outside what the app promises.
8. **Linux packaging.**
   - **Artifacts:** a `.deb`, an `.rpm` and an AppImage, built from
     the one Go binary and the built front end, on a `v*` tag by the
     workflow that publishes garam's other artifacts
     ([ADR-0039](./0039-a-version-tag-publishes-both-images-to-the-accounts-registry.md)).
     The `.deb` and the `.rpm` depend on the daemon's package
     (garam-bot#1231) and on garam's connector's package
     (garam#2134) rather than carrying them, since garam-bot's ADR
     0039 decision 4 has the app install the connector beside the
     daemon.
   - **Updates:** the app has no updater of its own. A `.deb` or an
     `.rpm` is updated by the package manager from the repository it
     was installed from, and an AppImage by the update information
     embedded in it (AppImageUpdate). Where that repository is hosted
     is not decided here.
   - **Flatpak and Snap:** not built now. A sandboxed app reaches the
     daemon's socket only through a filesystem permission, and the
     daemon admits a peer by uid (T-4). Whether the two work together
     is unmeasured; garam-bot's ADR 0053 §Signs the decision was wrong
     names a sandboxed app that cannot reach the socket, and the app
     waits for that evidence.
   - **macOS:** nothing is built or stubbed. A packaging target
     arrives with garam-bot#1263; what the core holds that is Linux's
     is the socket path and the credentials path, each one function.
9. **What the first scaffold carries.** `garam-desktop/` in
   `tooling/ci/modules` with a `make ci` gate, a build of the front
   end and the core in CI, and a test that starts the reference daemon
   and lists the place's Bots. It adds no screen and no style.

## Consequences

- Both clients are written in the language of the contracts they
  consume. The one for interface 12 is held to garam-bot's suite, so
  a client that drifts from the specification fails a test here.
- The sign-in is written once. `garam-cli/` changes with it, so the
  pull request that moves the session owes the CLI's gate.
- The app builds only where WebKitGTK and a C toolchain are present,
  so CI and a developer's machine each need the packages the
  Wails build names, in addition to Go and Node.
- A screen change is a change to a React component on the console's
  design system, and a page that is both in the console and in the app
  can share it.
- An app release is a garam release. A person who updates garam's
  server and not the app, or the reverse by more than one release,
  meets a server the app promised nothing about.
- Wails v3 is a line whose newest tag is `v3.1.0` and whose
  development continues in nightlies, so a bump of it is read as a
  possibly breaking change.
- No updater means no way to push a fix to an installed app faster
  than its package source moves.

## Signs the decision was wrong

- The Wails build breaks on a distribution's WebKitGTK often enough
  that the app is a build problem more than a product: the choice
  was a system web view, and Electron's bundled Chromium would fit.
- `lib/design/` cannot be built outside Next.js without copying
  components, which would show the app's front end belongs in the
  console's framework or that the library needed a split first.
- The front end needs a token or a socket the core refuses to give
  it, which would show the line between page and core was drawn in
  the wrong place.
- A third path appears, such as a screen that must read both the PC's
  daemon and the account to show one fact, and `registration/` grows
  into a second place where the two meet.
- People install the app and meet a server of another release more
  often than the lockstep release costs, and a version read from the
  server was needed after all.
- The sandboxed packages become the way most Linux users install,
  and the socket cannot be reached from one.
