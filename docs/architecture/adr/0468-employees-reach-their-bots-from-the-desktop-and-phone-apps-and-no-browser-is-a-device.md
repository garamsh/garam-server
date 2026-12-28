# ADR 0468: Employees reach their bots from the desktop and phone apps, and no browser is a device

> Status: accepted
> Date: 2026-12-28

Supersedes [ADR-0460](./0460-the-chat-with-a-pcs-bots-is-served-by-a-server-of-its-own-and-its-session-is-a-kind-that-only-the-remote-routes-read.md).

## Context

- ADR-0460 built the chat with a PC's bots in a browser: an origin, a
  server, pages, a session kind and a sign-out of their own, for the
  browser that garam ADR-0457 has approved as a device.
- The owner decided that employees use the desktop app and the phone
  app, and that there is no chat screen in a browser. The chat was never
  turned on in a deployment.

## Decision

1. **The web chat is removed**: its pages, `garam chat`, the `chat`
   client and session kinds, the sign-out that reached its origin, and
   its image, chart workload and release steps.
2. **No browser becomes a device.** The relay takes no entry that adds
   one and no approval that adds one, and a claim is an app's session
   alone. A browser's session still reads its person's devices.
3. **A session row of kind `chat` is found by no read.** The schema of
   the release before is left as it is, so that one can be gone back
   to; the release after drops the table `chat_sign_outs` and the kind
   from the constraints on `sessions`.

## Consequences

- One deployment, image and hostname fewer.
- What the relay does for a listed browser, its leaving above all, has
  nothing to do it for. It goes when the channel's specification drops
  the browser.
- The channel's specification still names the browser until garam
  changes it, so the relay refuses a list the specification takes.

## Signs the decision was wrong

- A person who has bots on a PC cannot use either app where they are.
