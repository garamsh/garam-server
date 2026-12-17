# ADR 0277: An organization keeps documents in folders that members edit together and the console lists them second in its menu

> Status: accepted; superseded in part by
> [ADR-0300](./0300-documents-become-cowork-pages-canvases-and-drawers-keeping-their-ids-and-history-and-the-documents-screens-go.md)
> (documents and folders become Cowork nodes, and deleting one, which
> this ADR left out (#2857), is moving the node to Cowork's trash) and
> by [ADR-0285](./0285-the-console-edits-a-canvas-node-with-the-excalidraw-editor-the-desktop-uses-and-saves-it-over-the-version-it-opened.md)
> (the console edits a canvas, #2855)
> Date: 2026-12-13

Drafted for #2817, under #2809 and the owner's mockup 8 (`ODocs`). It
amends
[ADR-0260](./0260-the-console-shell-is-a-rail-of-organizations-and-a-list-column-that-drills-from-the-organizations-menu.md)
decision 3 in one place: what the organization's menu lists, after
[ADR-0274](./0274-an-organization-has-a-chat-between-its-members-and-bots-that-the-console-shows-first-in-its-menu.md).

## Context

The desktop already keeps documents that several editors change: a
document has versions, a change written over an earlier version is
merged into the later ones by a rebase, and a canvas is a text format
(`garam-canvas 1`, one page line `# {"id","name"}` and one JSON element
per line) so the same merge reads it. A person and a bot are the same
participant, and an organization's data is checked by the organization
server (#2481). The platform has no documents, so the web console has no
screen for them, and ADR-0270 left the desktop's table of documents to
read a hub.

## Decision

1. **A document is kept by the platform per organization,** in
   `org_documents`: a title, a description, a format (`md`, `html`,
   `txt` or `canvas`), its content up to 128 KiB of valid UTF-8, an
   access (`edit` or `view`) for the organization's members, its author,
   the last editor, a version and the times. A folder
   (`org_document_folders`) has a name unique within the organization; a
   document is in one folder or none, and a folder's removal, when it
   comes, leaves its documents at the top. Every row is deleted with its
   organization.
2. **Every change is a version.** `org_document_versions` keeps the
   content of each version, so a change written over an earlier version
   has a base to be merged with. A change that alters nothing is
   refused and writes no version.
3. **A change names the version it was written over,** and the platform
   merges it into the document as it is now with the desktop's rebase
   (`internal/document`, copied from the desktop's core with the
   rendering left out). A change over the latest version is applied as
   it is. Where the same place changed, the change is refused with a
   conflict that says so, and nothing is written. A change over a
   version that does not exist is refused alike.
4. **A canvas is checked as the desktop reads it.** The content must
   parse as `garam-canvas 1` within the desktop's limits, or the
   draft or the change is refused, so a canvas the platform keeps is one
   the desktop opens.
5. **Who may do what is the organization's, twice.** Three permissions
   decide per organization, `iam:document.read` and `iam:document.write`
   (owners, administrators and members) and `iam:document.manage`
   (owners and administrators). Beyond them a document's access decides:
   with `view`, only its author and those who manage may change it;
   with `edit`, any member who writes. Sharing, which is changing the
   access, is the author's and those who manage. The same document
   answers `canEdit` and `canShare` for the caller, so a screen offers
   only what will be accepted.
6. **A document of another organization is not found.** A path that names
   a document under an organization it does not belong to answers as
   one that does not exist, and a caller who is no member of the
   organization is refused before anything is read.
7. **The API is seven routes:** `listDocumentFolders` and
   `createDocumentFolder` under `/orgs/{org}/document-folders`;
   `listDocuments` (by `folder`, with `top` for none, and a `before`
   cursor, 50 to a page, latest change first) and `createDocument` under
   `/orgs/{org}/documents`; and `getDocument` and `changeDocument`
   under `/orgs/{org}/documents/{document}`; and `moveOwnDocuments` at
   `/orgs/{org}/documents/mine`, which files every document the caller
   made in a folder (the top where none is named) and answers how many
   were elsewhere. A list carries no content. Filing writes no version,
   since where a document is kept is not its content, and it needs
   `iam:document.write` alone, since it moves only what the caller made.
8. **The console lists Documents second in the organization's menu,**
   after Chat and ahead of Bots, read with `iam:document.read`. **The
   folders are in the shell's list column,** under its Documents item and
   as the mockup draws them: each folder with how many documents it
   holds, and the documents in none. The Documents layout reports them
   to the column (`ReportShellFolders`), so they stay there on a
   document's page, and a folder is opened by `?folder=`. Its page
   (mockup 8 `ODocs`) is headed by the open folder with how many
   documents it holds in all, and lists that folder's documents with a
   format mark, who made each and when it changed; older pages are
   reached by a link that carries the cursor. Where a folder or the top
   is open and the caller may write, **Move mine here** files the
   caller's documents in it, after a confirmation that says whose
   documents it moves. A document's page shows
   its text as written (HTML is shown as text and never run), a canvas
   drawn page by page, who made and last changed it, who may do what to
   it, and, where `canEdit` or `canShare` says so, a dialog to change a
   text document or to share it. A read that was refused or never
   answered is said, and is never shown as an empty list.
9. **Every word is from the catalogue** (ADR-0256), in English and
   Korean: `documents.*`, `nav.documents` and `shell.documents.*`.

## Consequences

- **Move mine here moves within the organization.** The mockup draws it
  as moving a person's own documents into the organization, which then
  owns them. The platform keeps no personal documents, so what is built
  is filing the caller's documents of this organization in the open
  folder; the move from a person's own documents waits for a decision on
  where those live (#2863).
- **Where the screen differs from the mockup, on purpose.** The list
  column has no "Shared with" entry (#2856) or product entries, and the
  list has no Owner chip, no "Editing now" column (#2820) and no
  "Reviewer (bot)" row in the sharing panel (#2846). The column keeps a
  "No folder" row, since the documents in none are otherwise out of
  reach, and drops the All row: the Documents item is all of them.
- **A folder's name is one line,** as on the desktop (no tab or line
  break), so a folder is the same on both. A title may hold them, as the
  desktop's does not refuse them either.
- **The web console does not edit a canvas.** It draws one and the
  desktop edits it, because a drawing editor is a feature of its own
  (#2855). Creating a document of the canvas format is not offered on
  the web for the same reason.
- **Sharing is within the organization.** "Outside the organization" is
  always no access; a document shared with another organization, and the
  list of what others shared with this one, wait for the cross-
  organization model (#2856).
- **Who is editing now is not shown.** Presence is its own work (#2820).
- **A document and a folder cannot be deleted yet** (#2857): the
  desktop's hub has no deletion either, and a deletion needs a decision
  about the versions it leaves.
- **The machine side is not built.** A bot reads and writes documents
  through an API of its own (#2846); the permissions apply to a member
  (`Iam::User`) alone, as chat's do (ADR-0274).
- **The feed does not watch the document tables,** so the three writes
  are classified as writes no trigger watches.
- **A document is as long-lived as its organization.**

## Signs the decision was wrong

- **Conflicts are common.** If members meet refusals often, the merge
  should keep both sides' text with markers, as a decision of its own.
- **128 KiB is too small for a canvas.** The limit is a constant; a
  larger one changes the column's check and nothing else.

## Declined

- **Reading the desktop's documents from the platform.** The desktop hub
  is a person's own machine; an organization's documents are the
  organization's, so they are kept where the organization server checks
  them.
- **Last write wins.** It would lose a member's change silently, which
  the desktop's model exists to prevent.
