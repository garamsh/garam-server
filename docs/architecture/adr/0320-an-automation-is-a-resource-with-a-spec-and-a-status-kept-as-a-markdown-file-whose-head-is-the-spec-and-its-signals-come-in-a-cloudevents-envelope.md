# ADR 0320: An automation is a resource with a spec and a status, kept as a markdown file whose head is the spec, and its signals come in a CloudEvents envelope

> Status: accepted
> Date: 2026-12-15

Drafted for #2950, under the decision of #2465 (section 2 of its
2026-12-15 comment). It supersedes decision 17 of
[ADR-0219](./0219-the-first-release-is-a-local-hub-in-the-desktop-core-that-treats-bots-and-the-owner-as-participants.md)
and follows the file format of
[ADR-0290](./0290-a-personal-space-keeps-its-cowork-on-this-pc-as-markdown-node-files-in-the-organization-node-format.md).

## Context

ADR-0219 decision 17 made an automation a schedule, a bot and a text,
kept as a row of `hub.db`'s `automations` table, whose firing was the
owner's chat. #2465 settles automations in three layers: a floor that
holds what the hub records, condition fields that say what wakes one
and what its task may do, and the task itself in plain words. It also
settles that an automation is written as markdown with front matter,
as a Cowork node is. The table could not be read or written by the
owner or their bots without garam, held no condition and no limit on
the task, and mixed what the owner says with what the hub records.

## Decision

1. **An automation is a resource with a spec and a status.** Its spec
   is what the owner says: `bot`, `schedule` (none, or every N minutes
   or hours, daily or weekly at a time, as decision 17 had), `on`,
   `when` (the condition) and `allow` (the allow list). Its status is
   what the hub records: when it last fired, when it fires next (worked
   out as it is read, kept nowhere) and why its last firing failed, or
   why its file cannot be read. Its instruction is the owner's own
   words.
2. **It is a markdown file beside `hub.db`.** Each automation is
   `automations/<id>.md`: a head between `---` lines with one
   `key: JSON value` line for each set field of the spec, the
   `internal/document/disk` format, which YAML reads too; the
   instruction is the body. A file with no head, a head naming no bot
   or a key the spec does not have holds no automation: the list shows
   it with why, and it fires nothing. What the hub records is
   `automations/<id>.status.json` beside it, with the instant after
   which a due time is still to fire and when it was made, so that the
   spec the owner edits holds nothing the hub writes. An automation
   made on the screen is such a file; the owner may write one too, and
   one with no status file is due from when it was written. A change
   takes the lock on `automations/.lock`, and each file is written to a
   temporary file and renamed, so two processes never claim one due
   time twice.
3. **The first release's API is the desktop's service bindings.**
   `AutomationService` creates, reads, lists, changes and removes the
   resource for the page. The platform has no automation route.
4. **Signals come in a CloudEvents 1.0 envelope.** A signal has `id`,
   `source`, `specversion` `1.0` and `type`, and `time`, `subject`,
   `datacontenttype` and `data` where it has them. A schedule's signal
   is `sh.garam.automation.schedule`, its source
   `garam-desktop/automations/<id>` and its data the due time; a
   message's is `sh.garam.message.received`, its subject the sender and
   its data the sender, the text and the mark the message server put on
   it. A webhook's signal would be one more type in the same envelope;
   the desktop opens no connection from outside, so this release
   receives none and has no webhook code.
5. **The condition says which messages wake it.** `when` holds a scope,
   `org` (the default: messages from inside the organization alone) or
   `anyone` (inside it or outside it), senders and words. A message
   wakes the automation where the message server marked it in the
   organization, or outside it for `anyone`; from one of the senders
   where any are named; and holding every word, in any case, where any
   are named. A sender the server cannot tell never wakes one, and the
   desktop does not work out the mark itself: it is #2949's. A
   schedule's signal wakes its own automation whatever the condition
   says. Until #2949's marks reach the desktop, no message is offered
   to the automations, so every automation has a schedule; a message
   then wakes one through the same condition, with the message's text
   given to the task as quoted material after the owner's instruction,
   never as part of it.
6. **The allow list closes the task.** `allow` names tools by the names
   a bot's model reads, and outputs: `chat`, `mail`, `document` and
   `todo`, each a set of the hub's tools that make it. An empty list
   allows nothing. A firing marks its message with the automation's ID
   (`messages.automation`, desktop migration 0050), and a call the bot
   makes from that task is answered as failed, before any other check,
   where the automation does not allow the tool or is gone. A tool it
   allows still goes through the grants every call needs.
7. **The automations of before move into files once.** At the app's
   start each row of the `automations` table becomes a file with its
   ID, bot, schedule, text, whether it is on, its due times and its last
   firing. Such an automation chatted as the owner with no limit on its
   task, so it allows every tool (`allow: {"all":true}`, which only a
   conversion writes and the screen shows as such); a change may keep
   it or drop it, and no automation starts to allow every tool. A
   `.converted` file marks the move done; one cut short is taken up at
   the next start. The table stays for a release and goes in a later
   migration.
8. **Scripts and API calls as tasks are later**, as is the shape of
   webhooks garam sends out (CloudEvents or Standard Webhooks), which is
   its own issue.

## Consequences

- The owner and their bots read and write automations as files, and
  the hub's own records stay out of what they edit.
- A task an automation gives can do only what its owner allowed; an
  automation made on the screen with nothing ticked can only chat its
  instruction and read nothing.
- The conditions and the message signal are in the file and the code,
  and wake nothing until #2949 marks messages.
- `hub.db` keeps a table no code writes until the release after this
  one removes it.
