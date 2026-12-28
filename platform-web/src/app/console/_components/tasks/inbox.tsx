"use client";

import { SoleOrg } from "./sole-org";
import { InboxCardPane } from "@garam/design/inbox/card.tsx";
import { InboxTabs, inboxTabId } from "@garam/design/inbox/heading.tsx";
import { InboxEmpty } from "@garam/design/inbox/notice-list.tsx";
import {
  InboxDetailHead,
  InboxInitial,
  OrgBadge,
} from "@garam/design/components/inbox";
import {
  InboxChoose,
  InboxLetter,
  InboxReading,
} from "@garam/design/inbox/reading.tsx";
import { OrgFilter } from "@garam/design/inbox/org-filter.tsx";
import { TaskList } from "@garam/design/inbox/task-list.tsx";
import { SeatsProvider } from "@garam/design/seats/env.tsx";
import { SeatApplication } from "@garam/design/seats/application.tsx";
import { SeatRequest } from "@garam/design/seats/request.tsx";
import { BotAvatar } from "@garam/design/components/bot-avatar";
import { lookOfAnswer } from "@garam/design/lib/bot-look";
import type { Task } from "@garam/design/cowork/port/model.ts";
import { ExternalLink } from "lucide-react";
import { useRouter } from "next/navigation";
import {
  useCallback,
  useEffect,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
  use,
} from "react";

import { LocalTime } from "@/components/local-time";
import { Markdown } from "@garam/design/components/markdown";
import {
  answered,
  listMyChatCards,
  listMyDoneTasks,
  listMyTasks,
  taskModel,
} from "@/features/orgs/actions";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";

import {
  useAddressChoice,
  useAddressItem,
  useAddressValue,
  writeAddress,
} from "@/hooks/use-address";

import { useCardPort } from "../use-card-port";
import { coworkHref } from "../cowork/links";
import { chatHref } from "../navigation";
import {
  declineLetter,
  applicationsReader,
  seatLetters,
} from "../seats/seat-letters";
import { seatsEnv, seatsPort } from "../seats/seats-port";
import { HeadBack } from "../head-back";
import { UnreadLine } from "../unread-line";
import { useStatuses } from "../use-statuses";
import { merged, type Missed, readEveryOrg, without } from "./every-org";
import { InboxContext, type Letter, type MailOrg } from "./inbox-context";
import { kept, narrowedTo } from "./inbox-kept";
import { takeMenusRead } from "./menus-read";
import { Notices, useNotices } from "./notices";
import { OpenMenu } from "./open-menu";
import { PartyFace } from "./party-face";
import { RowsLoading } from "./rows-loading";
import { SeatRows } from "./seat-rows";
import { TaskPane } from "./task-pane";
import { usePolled } from "./use-polled";
import { When } from "./when";

/** How often the lists are read again. */
export const INBOX_MS = 10_000;

// Below this width the list and the open task take each other's place.
const narrow = () => !window.matchMedia("(min-width: 768px)").matches;

const taskKey = (task: Task) => `${task.org}/${task.page}`;

// The task a key of the address names; none where it is no task's.
function taskNamed(key: string | null) {
  const [, org, page] = /^([\w-]+)\/([\w-]+)$/.exec(key ?? "") ?? [];
  return org && page ? { org, page } : undefined;
}

const TABS = ["tasks", "notices"] as const;
type Tab = (typeof TABS)[number];

// The order the server answers the open tasks in: by stage, the latest
// move first within one.
const STAGES = ["yours", "delivered", "doing", "waiting", "done"];
const byStage = (a: Task, b: Task) =>
  STAGES.indexOf(a.stage) - STAGES.indexOf(b.stage) || b.last.at - a.last.at;
const byDone = (a: Task, b: Task) => (b.doneAt ?? 0) - (a.doneAt ?? 0);

const openPage = (token?: string, org?: string) =>
  answered(listMyTasks(token, org));
const donePage = (token?: string, org?: string) =>
  answered(listMyDoneTasks(token, org));
const cardPage = (token?: string, org?: string) =>
  answered(listMyChatCards(token, org));

type Open = Awaited<ReturnType<typeof readOpen>>;

type Kept = {
  tasks?: Open;
  notices?: ReturnType<typeof useNotices>["data"];
};

// Whether a task counts in the person's number, as garam's
// `counts.yours` does: their turn, not put off, and not one they gave
// themselves, have not begun and are asked nothing in.
const counted = (task: Task) =>
  task.stage === "yours" &&
  !task.later &&
  (task.questions > 0 ||
    task.status !== "planned" ||
    task.requestedBy.id !== task.assignee.id);

// Every open task, a page after another: what the person's turn is must
// not sit behind a button. `early` is given the first page where more
// follow: pages come in the list's own order, so later rows go below.
async function readOpen(
  asked: ReadonlySet<string>,
  early: (first: Open) => void,
  menus?: ReturnType<typeof takeMenusRead>,
): Promise<{
  tasks: Task[];
  counts: Awaited<ReturnType<typeof openPage>>["counts"];
  missed: Missed[];
}> {
  const page = async (token?: string, org?: string) => {
    const read =
      menus && token === undefined && org === undefined
        ? // One that failed is asked for again.
          await answered(menus).catch(() => openPage())
        : await openPage(token, org);
    if (
      token === undefined &&
      org === undefined &&
      read.nextPageToken !== undefined
    ) {
      early({
        tasks: read.tasks.map(taskModel),
        counts: read.counts,
        missed: without(read),
      });
    }
    return read;
  };
  const read = await readEveryOrg(page, Infinity, asked);
  const tasks = merged(
    read.pages.flatMap((page) => page.tasks.map(taskModel)),
    read.alone.flatMap((part) =>
      part.pages.flatMap((page) => page.tasks.map(taskModel)),
    ),
    taskKey,
    byStage,
    read.gapped,
  );
  const counts = { ...read.pages[read.pages.length - 1].counts };
  for (const part of read.alone) {
    const of = part.pages[part.pages.length - 1].counts;
    for (const stage of Object.keys(counts) as (keyof typeof counts)[])
      counts[stage] += of[stage];
  }
  return { tasks, counts, missed: read.missed };
}

/**
 * The bots' questions that wait for the person. A card that draws a
 * task's question is listed as that task.
 */
function useWaitingCards(asked: ReadonlySet<string>) {
  const read = useCallback(async () => {
    const read = await readEveryOrg(cardPage, Infinity, asked);
    const cards = merged(
      read.pages.flatMap((page) => page.cards),
      read.alone.flatMap((part) => part.pages.flatMap((page) => page.cards)),
      (card) => card.id,
      (a, b) => Date.parse(b.askedAt) - Date.parse(a.askedAt),
      read.gapped,
    );
    return { cards: cards.filter((card) => !card.task), missed: read.missed };
  }, [asked]);
  return usePolled(read, INBOX_MS);
}

/** The done tasks, as many pages of them as were asked for. */
function useDone(pages: number, asked: ReadonlySet<string>) {
  const read = useCallback(async () => {
    const read = await readEveryOrg(donePage, pages, asked);
    const tasks = merged(
      read.pages.flatMap((page) => page.tasks.map(taskModel)),
      read.alone.flatMap((part) =>
        part.pages.flatMap((page) => page.tasks.map(taskModel)),
      ),
      taskKey,
      byDone,
      read.gapped,
    );
    return { tasks, more: read.more, missed: read.missed };
  }, [pages, asked]);
  const polled = usePolled(pages > 0 ? read : null, INBOX_MS);
  // The rows there stay while a longer list is on its way.
  const [kept, setKept] = useState(polled.data);
  if (polled.data && polled.data !== kept) setKept(polled.data);
  return {
    data: polled.data ?? kept,
    failure: polled.failure,
    refresh: polled.refresh,
  };
}

/**
 * The person's Inbox (ADR-0377): the tasks and the notices of every
 * organization. `children` is the organization's mail, listed under the
 * notices.
 */
export function Inbox({
  org,
  person,
  initialTab,
  download,
  sole = false,
  children,
}: {
  /** The organization the Inbox is shown in, by its slug. */
  org: string;
  /** The signed-in person's GRN. */
  person: string;
  initialTab: "tasks" | "notices";
  /** Where the desktop app is had. */
  download: string;
  /** Whether the person belongs to one organization alone. */
  sole?: boolean;
  children: React.ReactNode;
}) {
  const t = useTranslator();
  // Most rows are of the organization shown, so its statuses are asked
  // for beside the lists and not after them.
  useStatuses([org]);
  // `?tab=` says which list shows, and `?open=` what stands beside it.
  const [tab, chooseTab] = useAddressChoice("tab", TABS, initialTab);
  const item = useAddressItem("open");
  // The organizations asked for again: held rather than state, so that
  // asking starts no read over and the rows there stay.
  const [asked] = useState(() => new Set<string>());
  const [held] = useState(() => kept.get(person) as Kept | undefined);
  // Drawn until the first read has every page.
  const [first, setFirst] = useState<Open>();
  // The first read alone takes the menu's: a later one is read anew.
  const opening = useRef(true);
  const readTasks = useCallback(() => {
    const menus = opening.current ? takeMenusRead() : undefined;
    opening.current = false;
    return readOpen(asked, setFirst, menus);
  }, [asked]);
  const open = usePolled(readTasks, INBOX_MS);
  // A kept copy that listed nothing is not shown: its "nothing" may no
  // longer be so.
  const tasks =
    open.data ?? (held?.tasks?.tasks.length ? held.tasks : undefined) ?? first;
  const read = useNotices(INBOX_MS, asked);
  const notices = {
    ...read,
    data:
      read.data ?? (held?.notices?.notices.length ? held.notices : undefined),
  };
  useEffect(() => {
    kept.set(person, { tasks, notices: notices.data });
  }, [person, tasks, notices.data]);
  // What of the person's seats waits for an answer.
  const seats = usePolled(seatLetters, INBOX_MS);
  // And the applications for the seats the person keeps.
  const [readApplications] = useState(applicationsReader);
  const applications = usePolled(readApplications, INBOX_MS);
  const applied: Letter[] = (applications.data?.list ?? []).map((one) => ({
    id: one.seat.id,
    org: one.org,
    orgName: one.orgName,
    senderName: one.seat.request!.member,
    subject: t("seat.applied.subject", {
      member: one.seat.request!.member,
      name: one.seat.name,
    }),
    body: "",
    sentAt: "",
    application: one.seat,
  }));
  const waiting: Letter[] = (seats.data ?? [])
    .filter((one) => one.skills)
    .map((one) => ({
      id: one.id,
      org: one.org,
      orgName: one.orgName,
      senderName: one.orgName,
      subject: t("skills.inbox", { count: one.skills! }),
      body: "",
      sentAt: "",
      skills: { bot: one.terms.name, count: one.skills! },
    }));
  const changes = (seats.data ?? []).filter((one) => !one.skills);
  const requests: Letter[] = changes.map((one) => ({
    id: one.id,
    org: one.org,
    orgName: one.orgName,
    senderName: one.orgName,
    subject: t(one.before ? "seat.request.changed" : "seat.request.subject", {
      organization: one.orgName,
      name: one.terms.name,
    }),
    body: "",
    sentAt: one.at,
    seat: {
      terms: one.terms,
      before: one.before,
      id: one.id,
      request: one.request,
      version: one.version,
    },
  }));
  const cards = useWaitingCards(asked);
  const questions: Letter[] = (cards.data?.cards ?? []).map((card) => ({
    id: card.id,
    org: card.org,
    orgName: card.orgName || card.org,
    senderName: card.botName || t("chat.aBot"),
    subject: "",
    body: "",
    sentAt: card.askedAt,
    card,
  }));
  const asking = [...questions, ...requests, ...waiting, ...applied];
  const cardsUnread = !!cards.failure || !!cards.data?.missed.length;
  const seatsUnread =
    !!seats.failure ||
    !!applications.failure ||
    applications.data?.failure !== undefined;
  const [selected, setSelected] = useState<Task>();
  const [hidden, setHidden] = useState(false);
  const list = useRef<HTMLDivElement>(null);
  const panel = useId();
  const openId = item.value;
  // What each tab had open, for coming back to it.
  const lastOpen = useRef<Partial<Record<Tab, string>>>({});
  const was = useRef({ tab, openId });
  // Where each list was scrolled to: a narrow screen takes the list out
  // of sight behind what is opened.
  const scrolled = useRef<Partial<Record<Tab, number>>>({});
  useLayoutEffect(() => {
    if (list.current) list.current.scrollTop = scrolled.current[tab] ?? 0;
  }, [tab, openId]);
  useEffect(() => {
    const before = was.current;
    was.current = { tab, openId };
    lastOpen.current[tab] = openId ?? undefined;
    // Back from what was open: its row has the focus again.
    if (before.tab !== tab || !before.openId || openId) return;
    [...(list.current?.querySelectorAll<HTMLElement>("[data-row]") ?? [])]
      .find((row) => row.dataset.row === before.openId)
      ?.focus({ preventScroll: true });
  }, [tab, openId]);
  // The mail read beside the list.
  const [letter, setLetter] = useState<Letter>();
  const openItem = item.open;
  const openLetter = useCallback(
    (one: Letter) => {
      setHidden(narrow());
      setLetter(one);
      openItem(one.id);
    },
    [openItem],
  );
  const yours = tasks?.counts.yours ?? 0;
  const unread = (notices.data?.unread ?? 0) + asking.length;

  // Whom the mail under the notices is from; unknown until it says.
  const [mail, mailFrom] = useState<readonly MailOrg[]>();

  // The organizations to narrow to: those of what is listed.
  const named = new Map<string, string>([
    ...(mail ?? []).map((one) => [one.id, one.name] as const),
    ...asking.map((one) => [one.org.split("/").pop()!, one.orgName] as const),
    ...(tasks?.tasks ?? []).flatMap((one) =>
      one.org ? [[one.org, one.orgName || one.org] as const] : [],
    ),
    ...(notices.data?.notices ?? []).flatMap((one) =>
      one.org ? [[one.org, one.orgName || one.org] as const] : [],
    ),
  ]);
  const orgs = [...named].map(([id, name]) => ({
    id,
    name,
    yours: (tasks?.tasks ?? []).filter((one) => one.org === id && counted(one))
      .length,
  }));
  // `?in=` says the organization narrowed to; the choice is also kept
  // for an Inbox opened without it.
  const narrowed = useAddressValue("in");
  const [kept0, setChosen] = useState(() => narrowedTo.get(person));
  const chosen = narrowed ?? kept0;
  const choose = (org: string | undefined) => {
    if (org === undefined) narrowedTo.delete(person);
    else narrowedTo.set(person, org);
    setChosen(org);
    writeAddress({ in: org ?? null }, "replace");
  };
  // One organization is nothing to choose between, and a choice kept
  // from when there were more narrows nothing.
  const several = orgs.length > 1;
  const only = several && named.has(chosen ?? "") ? chosen : undefined;
  const inOrg = (org: string | undefined) => !only || org === only;
  // Narrowing takes an open mail of another organization out of sight.
  const listed = asking.find((one) => one.id === openId);
  const letterRead = listed ?? (letter?.id === openId ? letter : undefined);
  const answeredSeat =
    (((letterRead?.seat || letterRead?.skills) && seats.data) ||
      (letterRead?.application && applications.data) ||
      (letterRead?.card && cards.data)) &&
    !listed;
  // A seat's letter is drawn as last read, not as it was when opened.
  const shownLetter =
    letterRead && !answeredSeat && inOrg(letterRead.org.split("/").pop())
      ? letterRead
      : undefined;

  // The task the address names, as a list has it where one does.
  const openTask = tab === "tasks" ? taskNamed(openId) : undefined;
  const seen =
    selected && taskKey(selected) === openId
      ? selected
      : tasks?.tasks.find((one) => taskKey(one) === openId);

  // What the pane holds on this tab.
  const opened = tab === "tasks" ? openTask : shownLetter;

  // Nothing has come at all: the screen is its heading and one line.
  const empty =
    mail?.length === 0 &&
    !open.failure &&
    !read.failure &&
    !seatsUnread &&
    !cardsUnread &&
    cards.data?.cards.length === 0 &&
    seats.data?.length === 0 &&
    applications.data?.list.length === 0 &&
    !!open.data &&
    !!read.data &&
    !!tasks &&
    tasks.tasks.length === 0 &&
    !tasks.counts.done &&
    tasks.missed.length === 0 &&
    !!notices.data &&
    notices.data.notices.length === 0 &&
    notices.data.missed.length === 0 &&
    !notices.data.outside;

  // A list not yet read has no number: its none is not known.
  const number = (count: number, read: boolean) =>
    read ? String(count) : undefined;

  const wayBack = (
    <HeadBack
      label={t("tasks.back")}
      // The head's padding is taken back, so the arrow stands where a
      // chat's does.
      className="-mr-3 -ml-4"
      // The row it was opened from is out of sight by now.
      autoFocus={hidden && tab === "notices"}
      back={item.close}
    />
  );

  return (
    <SoleOrg value={sole}>
      <InboxContext.Provider
        value={{
          only,
          noticed: notices.data?.notices.some((one) => inOrg(one.org)),
          mailFrom,
          opened: tab === "notices" ? (openId ?? undefined) : undefined,
          open: openLetter,
          found: setLetter,
        }}
      >
        {/* Below the sidebar's width the page's one bar is the list's
          heading, or the head of what is opened. */}
        <div data-fill data-own-bar data-pinned className="flex h-dvh min-h-0">
          <div
            ref={list}
            onScroll={(event) => {
              scrolled.current[tab] = event.currentTarget.scrollTop;
            }}
            className={`flex shrink-0 flex-col overflow-y-auto px-2 ${
              empty ? "w-full" : "w-full md:w-105 md:border-r"
            } ${opened ? "hidden md:flex" : ""}`}
          >
            <div className={empty ? "md:w-101" : undefined}>
              <InboxTabs
                title={t("tasks.title")}
                label={t("tasks.tabs")}
                lead={<OpenMenu />}
                panel={empty ? undefined : panel}
                shown={tab}
                show={(next) =>
                  chooseTab(next as Tab, {
                    open: lastOpen.current[next as Tab] ?? null,
                  })
                }
                tabs={[
                  {
                    key: "tasks",
                    label: t("tasks.tasks"),
                    count: number(yours, !!tasks),
                  },
                  {
                    key: "notices",
                    label: t("tasks.notifications"),
                    count: number(unread, !!notices.data),
                  },
                ]}
              />
            </div>
            {empty && <InboxEmpty line={t("tasks.empty")} />}
            {!empty && (
              <div className="flex flex-col gap-2 px-3 pb-1 empty:hidden">
                <OrgFilter
                  orgs={several ? orgs : []}
                  total={yours}
                  only={only}
                  choose={choose}
                  words={{
                    label: t("tasks.orgFilter"),
                    all: t("tasks.orgAll"),
                    allShort: t("tasks.orgAllShort"),
                  }}
                />
              </div>
            )}
            {!empty && tab === "tasks" && (
              <div
                id={panel}
                role="tabpanel"
                aria-labelledby={inboxTabId(panel, "tasks")}
                className="pb-2"
              >
                <Tasks
                  person={person}
                  open={
                    tasks && only
                      ? {
                          ...tasks,
                          tasks: tasks.tasks.filter((one) => one.org === only),
                        }
                      : tasks
                  }
                  only={only}
                  failed={!!open.failure}
                  asked={asked}
                  refresh={open.refresh}
                  selected={openTask && (openId ?? undefined)}
                  select={(task) => {
                    setHidden(narrow());
                    setSelected(task);
                    item.open(taskKey(task));
                  }}
                />
              </div>
            )}
            {/* The mail stays drawn, so that it can say it has none. */}
            <div
              id={tab === "notices" ? panel : undefined}
              role={tab === "notices" ? "tabpanel" : undefined}
              aria-labelledby={
                tab === "notices" ? inboxTabId(panel, "notices") : undefined
              }
              hidden={empty || tab !== "notices"}
              className={empty || tab !== "notices" ? "hidden" : "pb-4"}
            >
              {tab === "notices" && seatsUnread && (
                <UnreadLine
                  words={t("seat.inbox.unread")}
                  retry={t("orgMail.retry")}
                  again={() => {
                    seats.refresh();
                    applications.refresh();
                  }}
                />
              )}
              {tab === "notices" && cardsUnread && (
                <UnreadLine
                  words={t("chat.cardsUnread")}
                  retry={t("orgMail.retry")}
                  again={() => {
                    for (const one of cards.data?.missed ?? [])
                      asked.add(one.org);
                    cards.refresh();
                  }}
                />
              )}
              {tab === "notices" && (
                <SeatRows
                  letters={asking.filter((one) =>
                    inOrg(one.org.split("/").pop()),
                  )}
                />
              )}
              {tab === "notices" && (
                <Notices
                  notices={notices}
                  only={only}
                  mailed={
                    asking.length > 0 || mail?.some((one) => inOrg(one.id))
                  }
                />
              )}
              {children}
            </div>
          </div>
          {!empty && (
            <section
              aria-label={t("tasks.opened")}
              className={`min-h-0 min-w-0 flex-1 flex-col ${opened ? "flex" : "hidden md:flex"}`}
            >
              {openTask ? (
                <TaskPane
                  key={openId}
                  org={openTask.org}
                  page={openTask.page}
                  seen={seen}
                  person={person}
                  takeFocus={hidden}
                  back={wayBack}
                />
              ) : tab === "notices" && shownLetter?.card ? (
                <CardPane
                  key={shownLetter.id}
                  letter={shownLetter}
                  card={shownLetter.card}
                  back={wayBack}
                />
              ) : tab === "notices" && shownLetter ? (
                <LetterPane
                  key={shownLetter.id}
                  letter={shownLetter}
                  back={wayBack}
                  download={download}
                  answered={() => {
                    seats.refresh();
                    applications.refresh();
                  }}
                />
              ) : (
                <InboxChoose
                  line={t(
                    tab === "tasks" ? "tasks.choose" : "tasks.chooseMessage",
                  )}
                />
              )}
            </section>
          )}
        </div>
      </InboxContext.Provider>
    </SoleOrg>
  );
}

const slugOf = (grn: string) => grn.split("/").pop()!;

// A bot's question, answered beside the list.
function CardPane({
  letter,
  card,
  back,
}: {
  letter: Letter;
  card: NonNullable<Letter["card"]>;
  back: ReactNode;
}) {
  const router = useRouter();
  const port = useCardPort(card.org);
  return (
    <InboxCardPane
      card={card}
      bot={letter.senderName}
      avatar={
        <>
          {back}
          <InboxInitial name={letter.senderName} size="head" />
        </>
      }
      organization={letter.orgName}
      port={port}
      openChat={() => router.push(chatHref(card.org, card.bot))}
    />
  );
}

// An organization's mail, read beside the list.
function LetterPane({
  letter,
  back,
  download,
  answered,
}: {
  letter: Letter;
  back: ReactNode;
  download: string;
  /** Called once a seat's letter is answered. */
  answered: () => void;
}) {
  const locale = useLocale();
  const t = useTranslator();
  const env = useMemo(() => seatsEnv(t), [t]);
  const when = letter.sentAt ? (
    <LocalTime value={letter.sentAt} locale={locale} />
  ) : null;
  return (
    <>
      <InboxDetailHead
        avatar={
          <>
            {back}
            <InboxInitial name={letter.senderName} size="head" />
          </>
        }
        name={letter.senderName}
        // A seat's request is from the organization itself.
        affiliation={
          letter.seat || letter.skills ? undefined : (
            <OrgBadge name={letter.orgName} />
          )
        }
      />
      <InboxReading>
        {letter.skills ? (
          // Skills are accepted on the PC the bot runs on alone.
          <InboxLetter subject={letter.subject} when={null}>
            <p className="text-sm">{t("seat.request.onDesktop")}</p>
          </InboxLetter>
        ) : letter.seat ? (
          // A seat is accepted on the PC its bot will run on, and
          // declined here too.
          <SeatsProvider env={env}>
            <SeatRequest
              organization={letter.orgName}
              when={when}
              terms={letter.seat.terms}
              before={letter.seat.before}
              decline={() =>
                declineLetter(slugOf(letter.org), {
                  ...letter.seat!,
                  seat: letter.seat!.id,
                }).then(answered)
              }
              app={
                letter.seat.request
                  ? {
                      open: `garam://inbox/seat/${slugOf(letter.org)}/${slugOf(letter.seat.request)}`,
                      download,
                    }
                  : undefined
              }
            />
          </SeatsProvider>
        ) : letter.application ? (
          <SeatApplication
            env={env}
            port={seatsPort}
            org={letter.org}
            organization={letter.orgName}
            seat={letter.application}
            done={answered}
          />
        ) : (
          <InboxLetter subject={letter.subject} when={when}>
            <Markdown copyLabel={t("shared.copyCode")} text={letter.body} />
          </InboxLetter>
        )}
      </InboxReading>
    </>
  );
}

// The tasks as both apps draw them, and what of each list did not load.
function Tasks({
  person,
  open,
  only,
  failed,
  asked,
  refresh,
  selected,
  select,
}: {
  person: string;
  open?: Open;
  only?: string;
  failed: boolean;
  asked: Set<string>;
  refresh: () => void;
  selected?: string;
  select: (task: Task) => void;
}) {
  const t = useTranslator();
  const router = useRouter();
  const sole = use(SoleOrg);
  const [donePages, setDonePages] = useState(0);
  const done = useDone(donePages, asked);
  const statusOf = useStatuses(
    [...(open?.tasks ?? []), ...(done.data?.tasks ?? [])].flatMap((one) =>
      one.org ? [one.org] : [],
    ),
  );
  // One line for an organization, whichever of the two lists lacks it.
  const missed = new Map<string, Missed>(
    [
      ...(open?.missed ?? []),
      ...(donePages > 0 ? (done.data?.missed ?? []) : []),
    ].map((one) => [one.org, one]),
  );

  return (
    <TaskList
      t={t}
      keyOf={taskKey}
      viewer={() => person}
      spaceName={(task) => (sole ? "" : task.orgName || task.org)}
      botAvatar={(id, look) => (
        <BotAvatar
          botId={id}
          look={look ? lookOfAnswer(look, id) : undefined}
          size={36}
          className="shrink-0"
        />
      )}
      face={(task, party, avatar) => (
        <PartyFace
          status={task.org ? statusOf(task.org, party.id) : undefined}
          bot={party.bot}
        >
          {avatar}
        </PartyFace>
      )}
      when={(at) => <When value={new Date(at).toISOString()} />}
      current={selected}
      select={select}
      actions={(task) => [
        {
          key: "cowork",
          label: t("tasks.openInCowork"),
          icon: ExternalLink,
          quick: true,
          run: () => router.push(coworkHref(task.org, task.page)),
        },
      ]}
      tasks={open?.tasks}
      failed={failed}
      notes={
        <>
          {failed && (
            <p
              role="status"
              className="px-3 py-2 text-sm text-muted-foreground"
            >
              {t("tasks.unread")}
            </p>
          )}
          {[...missed.values()].map((one) => (
            <UnreadLine
              key={one.org}
              words={t("tasks.orgUnread", { name: one.name })}
              retry={t("tasks.retry")}
              retryName={t("tasks.retryOrg", { name: one.name })}
              again={() => {
                asked.add(one.org);
                refresh();
                done.refresh();
              }}
            />
          ))}
        </>
      }
      loading={<RowsLoading />}
      done={{
        open: donePages > 0,
        toggle: () => setDonePages(donePages > 0 ? 0 : 1),
        // Only every organization's done tasks are counted, and not where
        // one of them was not read.
        show:
          only || open?.missed.length
            ? t("tasks.show")
            : open?.counts.done
              ? t("tasks.showDone", { count: open.counts.done })
              : undefined,
        tasks: only
          ? done.data?.tasks.filter((one) => one.org === only)
          : done.data?.tasks,
        failed: !!done.failure && (
          <p role="status" className="px-3 py-2 text-sm text-muted-foreground">
            {t("tasks.unread")}
          </p>
        ),
        more: done.data?.more
          ? {
              label: t("tasks.more"),
              load: () => setDonePages(donePages + 1),
            }
          : undefined,
      }}
    />
  );
}
