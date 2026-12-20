import { Download, Trash2 } from "lucide-react";
import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";

import { LocalTime } from "@/components/local-time";
import {
  getOrg,
  lookupCoworkBacklinks,
  lookupCoworkChildren,
  lookupCoworkComments,
  lookupCoworkNode,
  lookupCoworkSharing,
  lookupCoworkPeople,
  lookupCoworkTree,
  type CoworkNode,
} from "@/features/orgs";
import { sizeText } from "@/lib/file-size";
import { readLocale } from "@/lib/locale-server";
import { readTimeZone } from "@/lib/time-zone-server";
import { translator, type Translate } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { CanvasSection } from "../../../../_components/cowork/canvas-editor";
import { CanvasView } from "../../../../_components/cowork/canvas-view";
import { TYPE_ICON, coworkHref } from "../../../../_components/cowork/types";
import {
  Comments,
  ExportMenu,
  PublishDialog,
  ShareDialog,
} from "../../../../_components/cowork/share";
import { EmptyState } from "../../../../_components/empty-state";
import { PageHeader } from "../../../../_components/page-header";
import { RefusedRead } from "../../../../_components/refused-read";
import { Children, Pages, ViewToggle, viewOf } from "../_components/children";
import { EditBody } from "../_components/edit-body";
import { CompleteTodo, EditSchedule, EditTodo } from "../_components/edit-item";
import { ItemSummary } from "../_components/items";
import { NewNode } from "../_components/new-node";
import { Backlinks, BodyText } from "../_components/references";
import { TrashList } from "../_components/trash-list";

/** Head metadata for the Cowork route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("cowork.pageTitle") };
}

type Params = {
  params: Promise<{ org: string; node: string }>;
  searchParams: Promise<{ view?: string; page?: string; edit?: string }>;
};

/** A node's name as people read it: the reserved drawers in words. */
function nameOf(node: Pick<CoworkNode, "name" | "reserved">, t: Translate) {
  if (node.reserved === "trash") return t("cowork.trash");
  if (node.reserved === "memory") return t("cowork.memory");
  return node.name;
}

/**
 * One node of the organization's Cowork (mockup 14 screens 05 and 08):
 * a drawer with what it holds in the view chosen, the trash with what
 * can be restored, a file to download, or any other node's body with
 * where to change it, a schedule's and a to-do's own fields above it
 * (ADR-0294), and what links it (ADR-0298). A page, a schedule and a
 * to-do are shared, published and exported from its header, and say
 * what is said about them below (screen 09, ADR-0299). A canvas is
 * drawn page by page (ADR-0300), and a member who writes in Cowork opens
 * it in the canvas editor to change it (ADR-0285). The path above it
 * leads back up the tree.
 */
export default async function CoworkNodePage({ params, searchParams }: Params) {
  const [{ org, node: id }, query] = await Promise.all([params, searchParams]);
  const [locale, timeZone] = await Promise.all([readLocale(), readTimeZone()]);
  const t = translator(locale);

  const [found, organization, tree, permissions, people, links] =
    await Promise.all([
      lookupCoworkNode(org, id),
      getOrg(org),
      lookupCoworkTree(org),
      checkPermissions(org, { write: { action: "iam:document.write" } }),
      lookupCoworkPeople(org),
      lookupCoworkBacklinks(org, id),
    ]);
  const backlinks = links.status === "ok" ? links.data.nodes : undefined;
  const everything = tree.status === "ok" ? tree.data.nodes : [];
  const said = (body: React.ReactNode) => (
    <div className="flex flex-col gap-6">
      <PageHeader title={t("cowork.title")} />
      {body}
    </div>
  );
  if (found.status === "unreachable" || organization.status === "unreachable") {
    return said(<ApiUnreachable subject={t("cowork.subject")} />);
  }
  if (found.status === "forbidden") {
    return said(<RefusedRead subject={t("cowork.subject")} />);
  }
  if (found.status !== "ok") notFound();
  const node = found.data;
  const mayWrite = permissions.get("write") !== "denied";
  const name = nameOf(node, t);
  const href = coworkHref(org, node.id);

  // The drawers above it, each a link where the tree knows its id.
  const names = node.path.split("/");
  const above = names.slice(0, -1).map((segment, index) => {
    const path = names.slice(0, index + 1).join("/");
    const known =
      tree.status === "ok"
        ? tree.data.nodes.find((candidate) => candidate.path === path)
        : undefined;
    return { path, name: known ? nameOf(known, t) : segment, id: known?.id };
  });
  const crumb =
    "text-muted-foreground underline-offset-4 hover:text-foreground hover:underline";
  const breadcrumb = (
    <nav aria-label={t("cowork.breadcrumb")} className="text-sm">
      <ol className="flex flex-wrap items-center gap-2">
        <li>
          <Link href={coworkHref(org)} className={crumb}>
            {organization.data.name}
          </Link>
        </li>
        {above.map((drawer) => (
          <li key={drawer.path} className="flex items-center gap-2">
            <span aria-hidden className="text-muted-foreground">
              /
            </span>
            {drawer.id ? (
              <Link href={coworkHref(org, drawer.id)} className={crumb}>
                {drawer.name}
              </Link>
            ) : (
              <span className="text-muted-foreground">{drawer.name}</span>
            )}
          </li>
        ))}
        <li className="flex items-center gap-2">
          <span aria-hidden className="text-muted-foreground">
            /
          </span>
          <span aria-current="page">{name}</span>
        </li>
      </ol>
    </nav>
  );

  if (node.type === "drawer") {
    const children = await lookupCoworkChildren(org, node.path, query.page);
    if (children.status === "unreachable") {
      return said(<ApiUnreachable subject={t("cowork.subject")} />);
    }
    if (children.status === "forbidden") {
      return said(<RefusedRead subject={t("cowork.subject")} />);
    }
    const nodes = children.data.nodes;
    const whole = !children.data.nextPageToken && !query.page;
    const count = whole ? nodes.length : undefined;

    if (node.reserved === "trash") {
      return (
        <div className="flex flex-col gap-6">
          {breadcrumb}
          <PageHeader title={name} count={count} />
          {nodes.length === 0 ? (
            <EmptyState icon={Trash2} title={t("cowork.trashEmpty")} />
          ) : (
            <TrashList
              org={org}
              nodes={nodes}
              mayWrite={mayWrite}
              locale={locale}
            />
          )}
          <Pages
            href={href}
            view="table"
            next={children.data.nextPageToken}
            pageToken={query.page}
            t={t}
          />
        </div>
      );
    }

    const view = viewOf(query.view, node.drawer);
    const defaultType = node.drawer?.defaultType ?? "page";
    const description = t("cowork.newItems", {
      type: t(`cowork.type.${defaultType}`),
    });
    const writable = mayWrite && !node.reserved;
    return (
      <div className="flex flex-col gap-6">
        {breadcrumb}
        <PageHeader
          title={name}
          count={nodes.length > 0 ? count : undefined}
          description={nodes.length > 0 ? description : undefined}
        >
          {nodes.length > 0 && <ViewToggle href={href} view={view} t={t} />}
          {writable && nodes.length > 0 && (
            <NewNode
              org={org}
              parent={node.path}
              parentName={node.name}
              defaultType={node.drawer?.defaultType}
            />
          )}
        </PageHeader>
        {nodes.length === 0 ? (
          <EmptyState
            icon={TYPE_ICON.drawer}
            title={t("cowork.empty")}
            action={
              writable && (
                <NewNode
                  org={org}
                  parent={node.path}
                  parentName={node.name}
                  defaultType={node.drawer?.defaultType}
                  first
                />
              )
            }
          />
        ) : (
          <Children
            org={org}
            nodes={nodes}
            drawer={node.drawer}
            view={view}
            people={people}
            rooms={everything}
            t={t}
            locale={locale}
            timeZone={timeZone}
          />
        )}
        <Pages
          href={href}
          view={view}
          next={children.data.nextPageToken}
          pageToken={query.page}
          t={t}
        />
      </div>
    );
  }

  const changed = (
    <p className="text-sm text-muted-foreground">
      {t(`cowork.type.${node.type}`)} ·{" "}
      {t("cowork.version", { version: node.version })} ·{" "}
      <LocalTime value={node.changedAt} locale={locale} />
    </p>
  );

  if (node.type === "file") {
    return (
      <div className="flex flex-col gap-6">
        {breadcrumb}
        <PageHeader title={name} />
        {changed}
        <Backlinks org={org} nodes={backlinks} t={t} />
        <section
          aria-label={t("cowork.file")}
          className="flex flex-col gap-3 text-sm"
        >
          {node.file ? (
            <>
              <p className="text-muted-foreground">
                {node.file.mediaType} · {sizeText(t, node.file.bytes)}
              </p>
              <p>
                <a
                  href={`${href}/file`}
                  download
                  className="inline-flex items-center gap-2 font-medium underline-offset-4 hover:underline"
                >
                  <Download aria-hidden className="size-4" />
                  {t("cowork.download")}
                </a>
              </p>
            </>
          ) : (
            <p className="text-muted-foreground">{t("cowork.noFile")}</p>
          )}
        </section>
      </div>
    );
  }

  // A page, a schedule or a to-do outside the trash is shared,
  // published and exported (mockup 14 screen 09, ADR-0299).
  const inTrash = node.path.startsWith(".trash/");
  const shareable =
    (node.type === "page" ||
      node.type === "schedule" ||
      node.type === "todo") &&
    !inTrash &&
    !node.path.startsWith(".memory/");
  const [sharing, comments] = shareable
    ? await Promise.all([
        lookupCoworkSharing(org, node.id),
        lookupCoworkComments(org, node.id),
      ])
    : [null, null];

  return (
    <div className="flex flex-col gap-6">
      {breadcrumb}
      <PageHeader title={name}>
        {mayWrite && sharing?.status === "ok" && (
          <ShareDialog
            org={org}
            id={node.id}
            name={node.name}
            sharing={sharing.data}
          />
        )}
        {mayWrite && sharing?.status === "ok" && (
          <PublishDialog
            org={org}
            id={node.id}
            name={node.name}
            token={sharing.data.publication?.token}
          />
        )}
        {shareable && <ExportMenu href={`${href}/export`} />}
        {mayWrite && node.schedule && (
          <EditSchedule
            org={org}
            node={node}
            schedule={node.schedule}
            people={people}
            rooms={everything.filter((room) => room.type === "chat_room")}
          />
        )}
        {mayWrite && node.todo && (
          <EditTodo org={org} node={node} todo={node.todo} people={people} />
        )}
        {mayWrite && node.todo && node.todo.status !== "done" && (
          <CompleteTodo org={org} node={node} todo={node.todo} />
        )}
        {mayWrite && node.type !== "canvas" && (
          <EditBody
            org={org}
            id={node.id}
            name={node.name}
            version={node.version}
            body={node.body ?? ""}
            nodes={everything}
            people={people}
            writing={query.edit !== undefined}
          />
        )}
      </PageHeader>
      {changed}
      <ItemSummary
        node={node}
        people={people}
        rooms={everything}
        t={t}
        locale={locale}
        timeZone={timeZone}
      />
      <Backlinks org={org} nodes={backlinks} t={t} />
      <section aria-label={t("cowork.body")} className="flex flex-col gap-3">
        {node.type === "canvas" && mayWrite && !inTrash ? (
          <CanvasSection
            org={org}
            id={node.id}
            version={node.version}
            content={node.body ?? ""}
          >
            {node.body ? (
              <CanvasView content={node.body} t={t} />
            ) : (
              <p className="text-sm text-muted-foreground">
                {t("cowork.noBody")}
              </p>
            )}
          </CanvasSection>
        ) : node.type === "canvas" && node.body ? (
          <CanvasView content={node.body} t={t} />
        ) : node.body ? (
          <BodyText
            org={org}
            body={node.body}
            nodes={everything}
            people={people}
          />
        ) : (
          <p className="text-sm text-muted-foreground">{t("cowork.noBody")}</p>
        )}
      </section>
      {comments?.status === "ok" && (
        <Comments
          comments={comments.data.comments}
          target={{ org, id: node.id }}
          mayComment={mayWrite}
        />
      )}
    </div>
  );
}
