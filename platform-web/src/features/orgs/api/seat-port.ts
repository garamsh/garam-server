"use server";

import { unstable_rethrow } from "next/navigation";
import { z } from "zod";

import type {
  Choice,
  SeatRight,
  SeatTerms,
} from "@garam/design/seats/model.ts";
import type { Seat } from "@garam/design/seats/port.ts";
import type { components } from "@garam/platform-sdk-ts/api";

import {
  GaramApiError,
  GaramUnreachableError,
  garamFetchAuthenticated,
  garamFetchEveryPage,
  parserFor,
} from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator, type MessageKey } from "@/lib/messages";
import { getSession } from "@/features/auth";
import { slugFromGrn } from "@/lib/grn";
import { checkPermissions } from "@/lib/permission-check";

import { findBotRegistration } from "./registered-bots";
import { listOrgs, lookupGroups, lookupOrgMembers, orgPath } from "./orgs";

/**
 * The console's reads and writes of an organization's seats (garam
 * ADR-0394). A refusal is answered as words, since a thrown error
 * reaches the browser with its message removed.
 */
export type SeatAnswer<T> =
  | { ok: true; data: T }
  // Unanswered where the step may have been taken all the same.
  | { ok: false; message: string; unanswered?: boolean };

type Schemas = components["schemas"];

const WHY: Record<string, MessageKey> = {
  "org.busy": "console.refusal.reason.org_busy",
  "bot_seat.changed": "seat.why.changed",
  "bot_seat.state": "seat.why.changed",
  "bot_seat.right_refused": "seat.why.rightRefused",
  "bot_seat.member_unknown": "seat.why.memberUnknown",
  "bot_seat.member_suspended": "seat.why.memberSuspended",
};

async function answer<T>(made: () => Promise<T>): Promise<SeatAnswer<T>> {
  try {
    return { ok: true, data: await made() };
  } catch (error) {
    const t = translator(await readLocale());
    // A refusal is the one answer that says nothing was taken.
    const unanswered = !(error instanceof GaramApiError && error.status < 500);
    if (error instanceof GaramUnreachableError) {
      return { ok: false, message: t("seat.why.unreachable"), unanswered };
    }
    if (error instanceof GaramApiError) {
      const said = WHY[error.reason?.code ?? ""];
      if (said) return { ok: false, message: t(said) };
      if (error.status === 403) {
        return { ok: false, message: t("seat.why.forbidden") };
      }
      if (error.status === 409) {
        return { ok: false, message: t("seat.why.changed") };
      }
    }
    // What garam said of it is for the log; a redirect goes on.
    unstable_rethrow(error);
    console.error(error);
    return { ok: false, message: t("seat.why.failed"), unanswered };
  }
}

const json = (method: string, body: unknown) => ({
  method,
  headers: { "content-type": "application/json" },
  body: JSON.stringify(body),
});

const ContactParser = z.object({ id: z.string(), name: z.string().optional() });

const RightParser = parserFor<Schemas["BotSeatRight"]>()(
  z.object({
    id: z.string(),
    kind: z.enum([
      "team",
      "project",
      "role",
      "page",
      "app_connection",
      "policy",
    ]),
    resource: z.string(),
    name: z.string().optional(),
    role: z.string().optional(),
    givable: z.boolean(),
  }),
);

type Listed = Pick<
  Schemas["BotSeat"],
  | "id"
  | "state"
  | "version"
  | "name"
  | "job"
  | "instructions"
  | "instructionsShown"
  | "teams"
  | "teamsApart"
  | "bot"
  | "request"
  | "leftOut"
  | "waiting"
>;

const SeatParser = parserFor<Listed>()(
  z.object({
    id: z.string(),
    state: z.enum(["open", "asked", "applied", "filled"]),
    version: z.number().int(),
    name: z.string(),
    job: z.string(),
    instructions: z.string().optional(),
    instructionsShown: z.boolean(),
    teams: z.array(ContactParser),
    teamsApart: z.array(ContactParser).optional(),
    bot: z
      .object({
        grn: z.string(),
        name: z.string(),
        owner: ContactParser,
        acceptedVersion: z.number().int(),
        declinedVersion: z.number().int().optional(),
        since: z.string(),
      })
      .optional(),
    request: z
      .object({
        id: z.string(),
        by: z.enum(["organization", "member"]),
        member: ContactParser,
        version: z.number().int(),
        at: z.string(),
      })
      .optional(),
    leftOut: z.array(RightParser).optional(),
    waiting: z
      .object({
        messages: z.number().int(),
        tasks: z.number().int(),
        from: z.array(ContactParser),
        since: z.string().optional(),
      })
      .optional(),
  }),
);

const SeatPageParser = parserFor<
  Pick<Schemas["BotSeatList"], "nextPageToken"> & { seats: Listed[] }
>()(
  z.object({
    seats: z.array(SeatParser),
    nextPageToken: z.string().optional(),
  }),
);

const RightListParser = parserFor<Schemas["BotSeatRightList"]>()(
  z.object({ rights: z.array(RightParser) }),
);

const named = (who: z.infer<typeof ContactParser>) =>
  who.name || slugFromGrn(who.id);

const seatsPath = (org: string) => `/orgs/${orgPath(org)}/seats`;

// A seat is addressed by its GRN, and its path takes the last segment.
const seatPath = (org: string, seat: string) =>
  `${seatsPath(org)}/${orgPath(slugFromGrn(seat))}`;

function seatOf(seat: Listed, me: string | undefined): Seat {
  return {
    id: seat.id,
    state: seat.state,
    version: seat.version,
    name: seat.name,
    job: seat.job,
    shown: seat.instructionsShown,
    teams: seat.teams.map((team) => team.id),
    teamsApart: (seat.teamsApart ?? []).map(named),
    bot: seat.bot && {
      grn: seat.bot.grn,
      name: seat.bot.name,
      owner: named(seat.bot.owner),
      acceptedVersion: seat.bot.acceptedVersion,
      declinedVersion: seat.bot.declinedVersion,
      mine: seat.bot.owner.id === me,
    },
    request: seat.request && {
      id: seat.request.id,
      member: named(seat.request.member),
      version: seat.request.version,
      mine: seat.request.member.id === me,
    },
    waiting: seat.waiting && {
      tasks: seat.waiting.tasks,
      messages: seat.waiting.messages,
    },
    leftOut: seat.leftOut?.length ?? 0,
  };
}

export async function readSeats(org: string): Promise<SeatAnswer<Seat[]>> {
  return answer(async () => {
    const [seats, session] = await Promise.all([
      garamFetchEveryPage(seatsPath(org), SeatPageParser, (page) => page.seats),
      getSession(),
    ]);
    const me = session.status === "signed-in" ? session.user.grn : undefined;
    return seats.map((seat) => seatOf(seat, me));
  });
}

export async function readSeatTerms(
  org: string,
  seat: string,
): Promise<SeatAnswer<SeatTerms>> {
  return answer(async () => {
    const read = await garamFetchAuthenticated(seatPath(org, seat), SeatParser);
    return {
      name: read.name,
      job: read.job,
      instructions: read.instructions,
    };
  });
}

export async function readSeatRights(
  org: string,
  seat: string,
): Promise<SeatAnswer<SeatRight[]>> {
  return answer(async () => {
    const { rights } = await garamFetchAuthenticated(
      `${seatPath(org, seat)}/rights`,
      RightListParser,
    );
    return rights.map(({ id, kind, name, role, givable }) => ({
      id,
      kind,
      name,
      role,
      givable,
    }));
  });
}

type Version = Pick<
  Schemas["BotSeatVersion"],
  "version" | "name" | "job" | "instructions" | "at"
>;

type Mine = Pick<
  Schemas["MyBotSeat"],
  "organization" | "seat" | "state" | "declinedVersion"
> & {
  terms: Version;
  acceptedTerms?: Version;
  request?: Pick<Schemas["BotSeatRequest"], "id" | "at">;
  skillsWaiting?: number;
};

const VersionParser = z.object({
  version: z.number().int(),
  name: z.string(),
  job: z.string(),
  instructions: z.string().optional(),
  at: z.string(),
});

const MyPageParser = parserFor<{ seats: Mine[]; nextPageToken?: string }>()(
  z.object({
    seats: z.array(
      z.object({
        organization: ContactParser,
        seat: z.string(),
        state: z.enum(["asked", "applied", "filled", "removed"]),
        declinedVersion: z.number().int().optional(),
        terms: VersionParser,
        acceptedTerms: VersionParser.optional(),
        request: z.object({ id: z.string(), at: z.string() }).optional(),
        skillsWaiting: z.number().int().optional(),
      }),
    ),
    nextPageToken: z.string().optional(),
  }),
);

/** What of the caller's seats waits for their answer. */
export type SeatLetter = {
  id: string;
  org: string;
  orgName: string;
  at: string;
  terms: SeatTerms;
  // The terms the bot runs with, where these are a change of them.
  before?: SeatTerms;
  // Which answer of the member's an answer names: the request's, and
  // the version of the terms read.
  request?: string;
  version: number;
  // Set where what waits is that many skills of the organization, which
  // are accepted on the PC the seat's bot runs on (garam ADR-0429).
  skills?: number;
};

const termsOf = ({ name, job, instructions }: Version): SeatTerms => ({
  name,
  job,
  instructions,
});

export async function readSeatLetters(): Promise<SeatAnswer<SeatLetter[]>> {
  return answer(async () => {
    const seats = await garamFetchEveryPage(
      "/me/bot-seats",
      MyPageParser,
      (page) => page.seats,
    );
    return seats.flatMap((mine) => {
      const { state, terms, acceptedTerms: accepted } = mine;
      const changed =
        state === "filled" &&
        accepted !== undefined &&
        terms.version > accepted.version &&
        mine.declinedVersion !== terms.version;
      const skills: SeatLetter[] = mine.skillsWaiting
        ? [
            {
              id: `skills:${mine.seat}`,
              org: mine.organization.id,
              orgName: named(mine.organization),
              at: "",
              terms: termsOf(terms),
              version: terms.version,
              skills: mine.skillsWaiting,
            },
          ]
        : [];
      if (state !== "asked" && !changed) return skills;
      return [
        ...skills,
        {
          id: mine.seat,
          org: mine.organization.id,
          orgName: named(mine.organization),
          at: (state === "asked" && mine.request?.at) || terms.at,
          terms: termsOf(terms),
          request: state === "asked" ? mine.request?.id : undefined,
          version: terms.version,
          before: changed ? termsOf(accepted) : undefined,
        },
      ];
    });
  });
}

/** Whom a seat may be asked of: the members who are not suspended. */
export async function readSeatMembers(
  org: string,
): Promise<SeatAnswer<Choice[]>> {
  return answer(async () => {
    const found = await lookupOrgMembers(org);
    if (found.status !== "ok") throw new Error("the members are not readable");
    return found.data
      .filter((member) => !member.suspendedAt)
      .map((member) => ({
        id: member.userGrn,
        name: member.nickname ?? slugFromGrn(member.userGrn),
      }));
  });
}

export async function readSeatTeams(
  org: string,
): Promise<SeatAnswer<Choice[]>> {
  return answer(async () => {
    const found = await lookupGroups(org);
    if (found.status !== "ok") throw new Error("the teams are not readable");
    return found.data.map((team) => ({ id: team.grn, name: team.name }));
  });
}

async function keepSeats(org: string) {
  const may = await checkPermissions(org, {
    keep: { action: "iam:bot.register" },
  });
  return may.get("keep");
}

/** Whether the caller may make seats and take the organization's steps. */
export async function mayKeepSeats(org: string): Promise<boolean> {
  return (await keepSeats(org)) !== "denied";
}

// A team's rights reach the bot only where the seat's list holds the
// team and whoever asks confirms it.
const addTeamRight = (org: string, seat: string, team: string) =>
  garamFetchAuthenticated(
    `${seatPath(org, seat)}/rights`,
    z.unknown(),
    json("POST", { kind: "team", resource: team }),
  );

export async function makeSeat(
  org: string,
  draft: {
    terms: SeatTerms & { instructions: string };
    teams: string[];
  },
): Promise<SeatAnswer<{ teamsFailed: boolean }>> {
  return answer(async () => {
    const made = await garamFetchAuthenticated(
      seatsPath(org),
      SeatParser,
      json("POST", {
        terms: draft.terms,
        teams: draft.teams,
      }),
    );
    // The seat is made, so a right that was not added is said and not
    // thrown: asking again would make another seat.
    let teamsFailed = false;
    for (const team of draft.teams) {
      try {
        await addTeamRight(org, made.id, team);
      } catch (error) {
        unstable_rethrow(error);
        console.error(error);
        teamsFailed = true;
      }
    }
    return { teamsFailed };
  });
}

/**
 * The seat's teams, and the rights the list holds for them: a team the
 * seat is not in has its right taken off, and every chosen team lacking one gets it,
 * one that failed before too.
 */
export async function setSeatTeams(
  org: string,
  seat: string,
  teams: string[],
): Promise<SeatAnswer<null>> {
  return answer(async () => {
    const { rights } = await garamFetchAuthenticated(
      `${seatPath(org, seat)}/rights`,
      RightListParser,
    );
    const held = rights.filter((right) => right.kind === "team");
    // Those rights go first, so a change that stops halfway
    // leaves the seat with less, never with a team it isn't in.
    for (const right of held) {
      if (!teams.includes(right.resource)) {
        await garamFetchAuthenticated(
          `${seatPath(org, seat)}/rights/${encodeURIComponent(right.id)}`,
          z.unknown(),
          { method: "DELETE" },
        );
      }
    }
    await garamFetchAuthenticated(
      seatPath(org, seat),
      z.unknown(),
      json("PATCH", { teams }),
    );
    for (const team of teams) {
      if (!held.some((right) => right.resource === team)) {
        await addTeamRight(org, seat, team);
      }
    }
    return null;
  });
}

export async function applyForSeat(
  org: string,
  of:
    | { seat: string; version: number }
    | { terms: SeatTerms & { instructions: string } },
): Promise<SeatAnswer<null>> {
  return answer(async () => {
    await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/seat-applications`,
      z.unknown(),
      json("POST", of),
    );
    return null;
  });
}

export async function withdrawSeatApplication(
  org: string,
  request: string,
  version: number,
): Promise<SeatAnswer<null>> {
  return answer(async () => {
    await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/seat-applications/${orgPath(request)}?version=${version}`,
      z.unknown(),
      { method: "DELETE" },
    );
    return null;
  });
}

export async function changeSeatTerms(
  org: string,
  seat: string,
  version: number,
  terms: SeatTerms & { instructions: string },
): Promise<SeatAnswer<null>> {
  return answer(async () => {
    await garamFetchAuthenticated(
      `${seatPath(org, seat)}/terms`,
      z.unknown(),
      json("PUT", { version, terms }),
    );
    return null;
  });
}

export async function showSeatInstructions(
  org: string,
  seat: string,
  shown: boolean,
): Promise<SeatAnswer<null>> {
  return answer(async () => {
    await garamFetchAuthenticated(
      seatPath(org, seat),
      z.unknown(),
      json("PATCH", { instructionsShown: shown }),
    );
    return null;
  });
}

export async function askForSeatBot(
  org: string,
  seat: string,
  member: string,
  version: number,
  rights: string[],
): Promise<SeatAnswer<null>> {
  return answer(async () => {
    await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/seat-requests`,
      z.unknown(),
      json("POST", { seat, member, version, rights }),
    );
    return null;
  });
}

export async function takeBackSeatRequest(
  org: string,
  request: string,
  version: number,
): Promise<SeatAnswer<null>> {
  return answer(async () => {
    await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/seat-requests/${orgPath(request)}?version=${version}`,
      z.unknown(),
      { method: "DELETE" },
    );
    return null;
  });
}

export async function approveSeatApplication(
  org: string,
  request: string,
  version: number,
  rights: string[],
): Promise<SeatAnswer<null>> {
  return answer(async () => {
    // Rights that were confirmed are given by the seat's approval alone.
    if (!rights.length && (await approveOlder(org, request, version))) {
      return null;
    }
    await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/seat-applications/${orgPath(request)}/approval`,
      z.unknown(),
      json("POST", { version, rights }),
    );
    return null;
  });
}

// An app from before the seats names its registration for its seat
// (ADR-0393).
const olderSlug = (seat: string) =>
  `reg-${seat.slice(seat.lastIndexOf("/") + 1)}`;

/**
 * Whether the application of the seat at that version is an older app's,
 * which waits for its registration to be approved. Terms changed by the
 * seat since are approved by the seat alone.
 */
async function isOlder(org: string, seat: string, version: number) {
  const found = await findBotRegistration(org, olderSlug(seat));
  return found?.state === "requested" && found.soulVersion === version;
}

export async function readOlderApplication(
  org: string,
  seat: string,
  version: number,
): Promise<SeatAnswer<boolean>> {
  return answer(() => isOlder(org, seat, version));
}

/**
 * Approving the seat does not approve an older app's registration, so
 * such an application is approved as that app knows it, while the
 * organization still answers that.
 */
async function approveOlder(org: string, request: string, version: number) {
  const seats = await readSeats(org);
  // A read that failed is not an application that is not there.
  if (!seats.ok) throw new Error(seats.message);
  const seat = seats.data.find((s) => s.request?.id === request);
  if (!seat || !(await isOlder(org, seat.id, version))) return false;
  await garamFetchAuthenticated(
    `/orgs/${orgPath(org)}/registered-bots/${orgPath(olderSlug(seat.id))}/approval`,
    z.unknown(),
    json("POST", { soulVersion: version }),
  );
  return true;
}

export async function refuseSeatApplication(
  org: string,
  request: string,
  version: number,
): Promise<SeatAnswer<null>> {
  return answer(async () => {
    await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/seat-applications/${orgPath(request)}/refusal`,
      z.unknown(),
      json("POST", { version }),
    );
    return null;
  });
}

export async function mailSeatBot(
  org: string,
  seat: string,
  body: string,
): Promise<SeatAnswer<null>> {
  return answer(async () => {
    await garamFetchAuthenticated(
      `${seatPath(org, seat)}/mail`,
      z.unknown(),
      json("POST", { body }),
    );
    return null;
  });
}

export async function removeSeatBot(
  org: string,
  seat: string,
  bot: string,
): Promise<SeatAnswer<null>> {
  return answer(async () => {
    await garamFetchAuthenticated(
      `${seatPath(org, seat)}/bot?bot=${encodeURIComponent(bot)}`,
      z.unknown(),
      { method: "DELETE" },
    );
    return null;
  });
}

export async function endSeat(
  org: string,
  seat: string,
  version: number,
  bot?: string,
): Promise<SeatAnswer<null>> {
  return answer(async () => {
    const query = new URLSearchParams({ version: String(version) });
    if (bot) query.set("bot", bot);
    await garamFetchAuthenticated(
      `${seatPath(org, seat)}?${query}`,
      z.unknown(),
      { method: "DELETE" },
    );
    return null;
  });
}

/** The member declines a request made of them. */
export async function declineSeat(
  org: string,
  request: string,
  version: number,
): Promise<SeatAnswer<null>> {
  return answer(async () => {
    await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/seat-requests/${orgPath(request)}/refusal`,
      z.unknown(),
      json("POST", { version }),
    );
    return null;
  });
}

/** The member declines the later terms of the seat their bot is in. */
export async function declineSeatTerms(
  org: string,
  seat: string,
  version: number,
): Promise<SeatAnswer<null>> {
  return answer(async () => {
    await garamFetchAuthenticated(
      `${seatPath(org, seat)}/terms/refusal`,
      z.unknown(),
      json("POST", { version }),
    );
    return null;
  });
}

/** A member's application for a seat of an organization the caller keeps. */
export type SeatApplicationLetter = {
  org: string;
  orgName: string;
  seat: Seat;
};

/**
 * The applications that wait in every organization whose seats the
 * caller keeps. An organization whose seats could not be read is named
 * in `failed`, with why, and leaves the others standing.
 */
export async function readSeatApplications(): Promise<
  SeatAnswer<{
    list: SeatApplicationLetter[];
    failed: string[];
    failure?: string;
  }>
> {
  return answer(async () => {
    const failed: string[] = [];
    let failure: string | undefined;
    const read = await Promise.all(
      (await listOrgs()).map(async (org) => {
        const slug = slugFromGrn(org.grn);
        // A question that fails is no refusal.
        const keep = await mayKeepSeats(slug).catch(() => true);
        if (!keep) return [];
        const seats = await readSeats(slug);
        if (!seats.ok) {
          failed.push(slug);
          failure = seats.message;
          return [];
        }
        return seats.data
          .filter((seat) => seat.state === "applied" && seat.request)
          .map((seat) => ({ org: slug, orgName: org.name, seat }));
      }),
    );
    return { list: read.flat(), failed, failure };
  });
}
