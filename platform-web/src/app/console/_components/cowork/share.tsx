"use client";

import { Download, Globe, Share2 } from "lucide-react";
import { useActionState, useState } from "react";

import { CopyField } from "@/components/copy-field";
import {
  changeSharedPage,
  commentCoworkNode,
  commentSharedPage,
  publishCoworkNode,
  setCoworkShares,
  unpublishCoworkNode,
  type RegistrationState,
} from "@/features/orgs/actions";
import type {
  CoworkComment,
  CoworkRecipient,
  CoworkShareRole,
  CoworkSharing,
} from "@/features/orgs";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import { Refusal } from "@garam/design/components/refusal";
import { Button } from "@garam/design/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import { Textarea } from "@garam/design/ui/textarea";

import { ActionDialog } from "../action-dialog";

const idle: RegistrationState = { status: "idle" };
const done = (state: RegistrationState) => state.status === "done";

/** The address of a published page's public link on this host. */
export function publicPath(token: string): string {
  return `/p/${encodeURIComponent(token)}`;
}

/**
 * Prints the HTML export of a page from a frame of its own, so the
 * person saves it as a PDF from the print dialog (ADR-0299). The frame
 * runs nothing: it may print, and nothing else.
 */
async function printPdf(href: string) {
  const response = await fetch(`${href}?format=html`);
  if (!response.ok) throw new Error(String(response.status));
  const html = await response.text();
  const frame = document.createElement("iframe");
  frame.setAttribute("sandbox", "allow-modals allow-same-origin");
  frame.setAttribute("aria-hidden", "true");
  frame.style.position = "fixed";
  frame.style.width = "0";
  frame.style.height = "0";
  frame.style.border = "0";
  frame.srcdoc = html;
  frame.onload = () => {
    frame.contentWindow?.print();
    setTimeout(() => frame.remove(), 60_000);
  };
  document.body.appendChild(frame);
}

/**
 * The page's ⋯ menu of mockup 14 screen 09: Export to Markdown, PDF or
 * HTML. `href` is the export route, which takes `?format=`.
 */
export function ExportMenu({ href }: { href: string }) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const [failed, setFailed] = useState(false);
  return (
    <div className="flex items-center gap-2">
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="outline" disabled={!hydrated}>
            <Download aria-hidden />
            {t("cowork.export")}
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="min-w-48">
          <DropdownMenuLabel>{t("cowork.export")}</DropdownMenuLabel>
          <DropdownMenuItem asChild>
            <a href={`${href}?format=markdown`} download>
              <Download aria-hidden />
              {t("cowork.export.markdown")}
            </a>
          </DropdownMenuItem>
          <DropdownMenuItem
            onSelect={() => {
              setFailed(false);
              printPdf(href).catch(() => setFailed(true));
            }}
          >
            <Download aria-hidden />
            {t("cowork.export.pdf")}
          </DropdownMenuItem>
          <DropdownMenuItem asChild>
            <a href={`${href}?format=html`} download>
              <Download aria-hidden />
              {t("cowork.export.html")}
            </a>
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {failed && (
        <span role="alert" className="text-sm text-destructive">
          {t("cowork.export.failed")}
        </span>
      )}
    </div>
  );
}

type Entry = { recipient: string; role: CoworkShareRole };

/** The recipients being chosen, sent as one JSON list with the form. */
function ShareFields({
  initial,
  recipients,
}: {
  initial: Entry[];
  recipients: CoworkRecipient[];
}) {
  const t = useTranslator();
  const [entries, setEntries] = useState<Entry[]>(initial);
  const [adding, setAdding] = useState("");
  const named = (id: string) => {
    const found = recipients.find((r) => r.id === id);
    if (!found) return id;
    return found.bot
      ? t("cowork.share.botNamed", { name: found.name })
      : found.name || id;
  };
  const left = recipients.filter(
    (r) => !entries.some((entry) => entry.recipient === r.id),
  );
  return (
    <div className="flex flex-col gap-3">
      <input type="hidden" name="shares" value={JSON.stringify(entries)} />
      {entries.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t("cowork.share.nobody")}
        </p>
      ) : (
        <ul className="flex flex-col gap-2" aria-label={t("cowork.share.who")}>
          {entries.map((entry) => (
            <li key={entry.recipient} className="flex items-center gap-2">
              <span className="min-w-0 flex-1 truncate text-sm">
                {named(entry.recipient)}
              </span>
              <select
                aria-label={t("cowork.share.roleOf", {
                  name: named(entry.recipient),
                })}
                className="rounded-md border bg-background px-2 py-1 text-sm"
                value={entry.role}
                onChange={(event) =>
                  setEntries(
                    entries.map((e) =>
                      e.recipient === entry.recipient
                        ? { ...e, role: event.target.value as CoworkShareRole }
                        : e,
                    ),
                  )
                }
              >
                <option value="view">{t("cowork.share.view")}</option>
                <option value="comment">{t("cowork.share.comment")}</option>
                <option value="edit">{t("cowork.share.edit")}</option>
                <option value="manage">{t("cowork.share.manage")}</option>
              </select>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() =>
                  setEntries(
                    entries.filter((e) => e.recipient !== entry.recipient),
                  )
                }
              >
                {t("cowork.share.remove")}
              </Button>
            </li>
          ))}
        </ul>
      )}
      {left.length > 0 && (
        <div className="flex items-center gap-2">
          <select
            aria-label={t("cowork.share.add")}
            className="min-w-0 flex-1 rounded-md border bg-background px-2 py-1 text-sm"
            value={adding}
            onChange={(event) => setAdding(event.target.value)}
          >
            <option value="">{t("cowork.share.pick")}</option>
            {left.map((r) => (
              <option key={r.id} value={r.id}>
                {r.bot
                  ? t("cowork.share.botNamed", { name: r.name })
                  : r.name || r.id}
              </option>
            ))}
          </select>
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={adding === ""}
            onClick={() => {
              setEntries([...entries, { recipient: adding, role: "comment" }]);
              setAdding("");
            }}
          >
            {t("cowork.share.addButton")}
          </Button>
        </div>
      )}
    </div>
  );
}

/**
 * Share of screen 09: who the page is shared with, each reading and
 * commenting unless allowed to edit (ADR-0299).
 */
export function ShareDialog({
  org,
  id,
  name,
  sharing,
}: {
  org: string;
  id: string;
  name: string;
  sharing: CoworkSharing;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  return (
    <ActionDialog
      trigger={
        <Button variant="outline" disabled={!hydrated}>
          <Share2 aria-hidden />
          {t("cowork.share")}
          {sharing.shares.length > 0 && ` · ${sharing.shares.length}`}
        </Button>
      }
      title={t("cowork.share.title", { name })}
      description={<p>{t("cowork.share.said")}</p>}
      action={setCoworkShares}
      initialState={idle}
      fields={{ org, id }}
      confirmLabel={t("cowork.save")}
      dismissLabel={t("cowork.dismiss")}
      pendingLabel={t("cowork.pending")}
      done={done}
    >
      {() => (
        <ShareFields
          initial={sharing.shares.map((s) => ({
            recipient: s.recipient,
            role: s.role,
          }))}
          recipients={[
            ...sharing.recipients,
            // One shared with who is no longer offered keeps a name.
            ...sharing.shares
              .filter(
                (s) => !sharing.recipients.some((r) => r.id === s.recipient),
              )
              .map((s) => ({ id: s.recipient, name: s.name, bot: s.bot, org })),
          ]}
        />
      )}
    </ActionDialog>
  );
}

/**
 * Publish of screen 09: an organization's page at a public link that
 * anyone holding it reads, signed in or not, until it is unpublished.
 */
export function PublishDialog({
  org,
  id,
  name,
  token,
}: {
  org: string;
  id: string;
  name: string;
  token?: string;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  if (token) {
    const link = hydrated
      ? `${window.location.origin}${publicPath(token)}`
      : publicPath(token);
    return (
      <ActionDialog
        trigger={
          <Button variant="outline" disabled={!hydrated}>
            <Globe aria-hidden />
            {t("cowork.published")}
          </Button>
        }
        title={t("cowork.publish.title", { name })}
        description={
          <div className="flex flex-col gap-2">
            <p>{t("cowork.publish.live")}</p>
            <CopyField label={t("cowork.publish.link")} value={link} />
          </div>
        }
        action={unpublishCoworkNode}
        initialState={idle}
        fields={{ org, id }}
        confirmLabel={t("cowork.unpublish")}
        dismissLabel={t("cowork.dismiss")}
        pendingLabel={t("cowork.pending")}
        destructive
        done={done}
      />
    );
  }
  return (
    <ActionDialog
      trigger={
        <Button variant="outline" disabled={!hydrated}>
          <Globe aria-hidden />
          {t("cowork.publish")}
        </Button>
      }
      title={t("cowork.publish.title", { name })}
      description={<p>{t("cowork.publish.said")}</p>}
      action={publishCoworkNode}
      initialState={idle}
      fields={{ org, id }}
      confirmLabel={t("cowork.publish")}
      dismissLabel={t("cowork.dismiss")}
      pendingLabel={t("cowork.pending")}
      done={done}
    />
  );
}

/**
 * What is said about a shared page, the oldest first, and a box to say
 * more: as a member of the organization (`org` and `id`), or as one it
 * is shared with (`share`).
 */
export function Comments({
  comments,
  target,
  mayComment = true,
}: {
  comments: CoworkComment[];
  target: { org: string; id: string } | { share: string };
  /** Whether the box to say more is offered. */
  mayComment?: boolean;
}) {
  const t = useTranslator();
  const action = "share" in target ? commentSharedPage : commentCoworkNode;
  const [state, formAction, pending] = useActionState(action, idle);
  const [draft, setDraft] = useState("");
  return (
    <section aria-label={t("cowork.comments")} className="flex flex-col gap-3">
      <h2 className="text-sm font-medium">{t("cowork.comments")}</h2>
      {comments.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t("cowork.comments.none")}
        </p>
      ) : (
        <ul className="flex flex-col gap-2">
          {comments.map((c) => (
            <li key={c.id} className="rounded-md border p-3 text-sm">
              <p className="font-medium">
                {(c.bot
                  ? t("cowork.share.botNamed", { name: c.name })
                  : c.name) || c.author}
              </p>
              <p className="whitespace-pre-wrap">{c.body}</p>
            </li>
          ))}
        </ul>
      )}
      {mayComment && (
        <form
          action={(data) => {
            formAction(data);
            setDraft("");
          }}
          className="flex flex-col gap-2"
        >
          {"share" in target ? (
            <input type="hidden" name="share" value={target.share} />
          ) : (
            <>
              <input type="hidden" name="org" value={target.org} />
              <input type="hidden" name="id" value={target.id} />
            </>
          )}
          <Textarea
            name="body"
            rows={3}
            maxLength={8192}
            aria-label={t("cowork.comments.write")}
            placeholder={t("cowork.comments.write")}
            value={draft}
            onChange={(event) => setDraft(event.target.value)}
          />
          {state.status === "error" && state.message && (
            <Refusal>{state.message}</Refusal>
          )}
          <div>
            <Button type="submit" disabled={pending || draft.trim() === ""}>
              {pending ? t("cowork.pending") : t("cowork.comments.send")}
            </Button>
          </div>
        </form>
      )}
    </section>
  );
}

/**
 * Changes the body of a page shared with the person to edit, over the
 * version it was drawn from: an organization's page merges it, and a
 * personal page's copy refuses it where it changed since (ADR-0299).
 */
export function EditShared({
  share,
  name,
  version,
  body,
}: {
  share: string;
  name: string;
  version: number;
  body: string;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  return (
    <ActionDialog
      trigger={<Button disabled={!hydrated}>{t("cowork.edit")}</Button>}
      title={name}
      action={changeSharedPage}
      initialState={idle}
      fields={{ share, version }}
      confirmLabel={t("cowork.save")}
      dismissLabel={t("cowork.dismiss")}
      pendingLabel={t("cowork.pending")}
      done={done}
    >
      {() => (
        <label className="flex flex-col gap-1">
          <span>{t("cowork.body")}</span>
          <Textarea
            name="body"
            rows={14}
            maxLength={131072}
            defaultValue={body}
          />
        </label>
      )}
    </ActionDialog>
  );
}
