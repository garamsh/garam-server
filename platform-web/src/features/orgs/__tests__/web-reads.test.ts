import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import * as actions from "@/features/orgs/actions";
import { ordering } from "@/features/orgs/api/cowork-order";

// Every request the browser's side makes, held until a test answers it.
let sent: { url: string; answer: (body: unknown) => void }[] = [];

beforeEach(() => {
  sent = [];
  vi.stubGlobal("fetch", (input: RequestInfo | URL) => {
    return new Promise<Response>((resolve) => {
      sent.push({
        url: String(input),
        answer: (body) => resolve(Response.json(body)),
      });
    });
  });
});

// A read left under way would be joined by the next test.
afterEach(async () => {
  for (const { answer } of sent) answer({ ok: true, data: {} });
  await new Promise((resolve) => setTimeout(resolve, 0));
  vi.unstubAllGlobals();
});

const names = () =>
  sent.map(({ url }) => new URL(url, "http://console").pathname);

// What each screen reads as it opens or while it is open.
const SCREENS: [string, string[], () => Promise<unknown>[]][] = [
  [
    "every screen's menu",
    ["listMyTasks", "readSeatLetters", "readSeatApplications"],
    () => [
      actions.listMyTasks(),
      actions.readSeatLetters(),
      actions.readSeatApplications(),
    ],
  ],
  [
    "teams",
    ["readTeamsScreen", "readAbouts", "readSeats", "mayKeepSeats"],
    () => [
      actions.readTeamsScreen("acme"),
      actions.readAbouts("acme", ["a"]),
      actions.readSeats("acme"),
      actions.mayKeepSeats("acme"),
    ],
  ],
  [
    "a bot's page",
    ["listBotWorkspacePorts"],
    () => [actions.listBotWorkspacePorts("acme", "bot", "workspace")],
  ],
  [
    "skills",
    [
      "readSkills",
      "readSkill",
      "readSkillVersion",
      "readSkillTeams",
      "readSkillMembers",
    ],
    () => [
      actions.readSkills("acme"),
      actions.readSkill("acme", "page"),
      actions.readSkillVersion("acme", "page", 1),
      actions.readSkillTeams("acme"),
      actions.readSkillMembers("acme"),
    ],
  ],
  [
    "the skill library",
    ["readSkillLibrary", "readLibraryOrgs"],
    () => [actions.readSkillLibrary(), actions.readLibraryOrgs()],
  ],
  [
    "a bot's skills",
    ["readBotSkills", "readSkillText"],
    () => [
      actions.readBotSkills("acme", "bot"),
      actions.readSkillText("acme", "page"),
    ],
  ],
  [
    "notification settings",
    ["readNotifications"],
    () => [actions.readNotifications()],
  ],
  [
    "chat",
    ["newestMessage"],
    () => [actions.newestMessage("acme", "grn:user")],
  ],
  [
    "cowork, its folder and its agenda",
    ["offersNewFolder", "listMyCoworkAgenda"],
    () => [actions.offersNewFolder("acme"), actions.listMyCoworkAgenda("acme")],
  ],
];

describe("the browser's reads", () => {
  it.each(SCREENS)("of %s are sent together as GETs", (_, reads, ask) => {
    void Promise.allSettled(ask());

    expect(names()).toEqual(reads.map((name) => `/reads/cowork/${name}`));
  });

  it("is sent once for those who ask while it is under way", async () => {
    const first = actions.readSeatLetters();
    const second = actions.readSeatLetters();

    expect(sent).toHaveLength(1);
    sent[0].answer({ ok: true, data: [] });
    expect(await first).toEqual(await second);

    void actions.readSeatLetters();
    expect(sent).toHaveLength(2);
  });

  it("is sent again when a write was made since it was asked", async () => {
    void actions.readSeatLetters();
    const writes = ordering({ write: async () => {} });

    await writes.write();
    void actions.readSeatLetters();
    await vi.waitFor(() => expect(sent).toHaveLength(2));
  });

  it("asks about many people in several reads sent together", () => {
    const ids = Array.from({ length: 120 }, (_, n) => `id-${n}`);

    void actions.readAbouts("acme", ids);

    const asked = sent.map(
      ({ url }) =>
        JSON.parse(new URL(url, "http://console").searchParams.get("args")!)[1]
          .length,
    );
    expect(asked).toEqual([50, 50, 20]);
  });

  it("is not held for a report that the person is here", () => {
    void Promise.allSettled([actions.reportPresence("acme", "online")]);
    const before = sent.length;

    void actions.readSeatLetters();

    expect(names().slice(before)).toEqual(["/reads/cowork/readSeatLetters"]);
  });

  it("is rejected once signed out, where no reply says why", async () => {
    vi.stubGlobal("window", {
      location: { pathname: "/console", search: "", assign: () => {} },
    });
    vi.stubGlobal("fetch", async () => new Response(null, { status: 401 }));

    await expect(actions.readSeatLetters()).rejects.toMatchObject({
      status: 401,
    });
  });

  it("refuses more people in one read than one address holds", async () => {
    const { coworkRead } =
      await import("@/features/orgs/api/cowork-read-table");
    const ids = (count: number) => Array<string>(count).fill("id");

    expect(coworkRead("readAbouts", ["acme", ids(51)])).toEqual({
      refused: "arguments",
    });
    const taken = coworkRead("readAbouts", ["acme", ids(50)]);
    expect(taken).toHaveProperty("read");
    // Only that it is taken: the fetch here answers no server read.
    if ("read" in taken) taken.read.catch(() => {});
  });
});
