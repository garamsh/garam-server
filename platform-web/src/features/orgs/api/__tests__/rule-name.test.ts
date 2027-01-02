import { describe, expect, it } from "vitest";

import { translator } from "@/lib/messages";

import type { IamPolicy } from "../policies";
import { ruleName, ruleSays, type Named } from "../rule-name";

const ORG = "grn:root/iam/org/acme";
const BOT = `${ORG}/bot/jin`;
const USER = "grn:root/iam/user/u-1";
const DOC = `${ORG}/document/d-1`;
const BLANK = `${ORG}/document/d-2`;
const FOLDER = `${ORG}/document/d-3`;

const named = (locale: "en" | "ko"): Named => ({
  t: translator(locale),
  person: () => "Ada",
  thing: (grn) => ({ [ORG]: "Acme", [BOT]: "jin" })[grn],
  app: (slug) =>
    slug === "garam-bot-connector"
      ? translator(locale)("permissions.link.name.clusterProgram")
      : "Notes",
  title: (grn) => ({ [DOC]: "Plan", [BLANK]: "", [FOLDER]: "Sales" })[grn],
  folder: (grn) => grn === FOLDER,
  names: {
    org: { grn: ORG, name: "Acme" },
    members: [],
    teams: [],
    bots: [],
    projects: [],
    installations: [],
    operators: [],
    clusters: [],
    actions: [],
    catalogue: [],
  },
});

const policy = (of: Partial<IamPolicy>): IamPolicy => ({
  id: "p-1",
  name: "Rule",
  kind: "permit",
  status: "active",
  defaultVersion: 1,
  ...of,
});

const link = (principal: string, resource: string, role: string) =>
  ({
    kind: "role-link",
    roleLink: { principal, resource, role, scope: "organization" },
  }) as IamPolicy["body"];

// Every name the platform stores a rule under, with who wrote it.
const WRITTEN: [string, string, IamPolicy["body"]?][] = [
  ["role link owner", "members", link(USER, ORG, "owner")],
  ["role link admin", "members", link(USER, ORG, "admin")],
  ["role link member", "members", link(USER, ORG, "member")],
  ["team grant admin", "members", link(USER, ORG, "admin")],
  ["scoped role link member", "members", link(USER, ORG, "member")],
  ["bot worker link", "bots", link(BOT, ORG, "worker")],
  ["bot owner link", "bots", link(USER, BOT, "owner")],
  ["document share view", "documents"],
  ["document share manage", "documents"],
  ["document page edit", "documents"],
  ["document listed only", "documents"],
  ["document bot home", "documents"],
  ["document default view", "documents"],
  ["document author", "documents"],
  ["garam-bot-connector iam:bot.host", "clusters"],
  ["notes-app iam:something.new", "clusters"],
];

const INSIDE = /\b(link|document (page|folder|default)|grant)\b|iam:|connector/;

describe("the name of a rule the platform wrote", () => {
  it.each(WRITTEN)("reads %s", (name, managedBy, body) => {
    for (const locale of ["ko", "en"] as const) {
      const said = ruleName(policy({ name, managedBy, body }), named(locale));
      expect(said).not.toBe(name);
      expect(said).not.toMatch(INSIDE);
      expect(said).not.toBe(
        translator(locale)("permissions.link.name.automatic"),
      );
    }
  });

  it("never shows a stored name it does not know", () => {
    for (const managedBy of ["documents", "clusters", "members", "later"]) {
      expect(
        ruleName(policy({ name: "kept inside thing", managedBy }), named("en")),
      ).toBe("Automatic rule");
    }
  });

  it("says what each does in the reader's words", () => {
    const said = (name: string, managedBy: string) =>
      ruleName(policy({ name, managedBy }), named("ko"));

    expect(said("document share edit", "documents")).toBe("문서 공유");
    expect(said("document default edit", "documents")).toBe("구성원 기본 권한");
    expect(said("garam-bot-connector iam:bot.host", "clusters")).toBe(
      "클러스터 관리 프로그램의 봇 호스팅 권한",
    );
  });

  it("names the document a rule is on, where the reader may see it", () => {
    const said = (name: string, resource: string) =>
      ruleName(policy({ name, managedBy: "documents", resource }), named("ko"));

    expect(said("document page edit", DOC)).toBe("'Plan' 공유");
    expect(said("document share view", FOLDER)).toBe("'Sales' 폴더 공유");
    expect(said("document listed only", DOC)).toBe("'Plan' 목록에만 보이기");
    expect(said("document bot home", DOC)).toBe("'Plan' 봇 전용");
    expect(said("document share edit", BLANK)).toBe("제목 없는 문서 공유");
    expect(said("document share edit", `${ORG}/document/hidden`)).toBe(
      "볼 수 없는 문서 공유",
    );
  });

  it("leaves the name a person gave", () => {
    expect(ruleName(policy({ name: "bot owner link" }), named("ko"))).toBe(
      "bot owner link",
    );
  });
});

describe("what a rule says in the list", () => {
  const said = (of: Partial<IamPolicy>) => ruleSays(policy(of), named("ko"));

  it("is who, the role and over what of a role link", () => {
    expect(said({ body: link(USER, ORG, "admin") })).toEqual({
      kind: "role",
      subject: "Ada",
      role: "관리자",
      over: "Acme 전체",
    });
  });

  it("calls the owner of a bot the bot's owner", () => {
    expect(said({ body: link(USER, BOT, "owner") })).toMatchObject({
      role: "봇 소유자",
      over: "jin",
    });
  });

  it("is the choices where the list reads them", () => {
    const choices = { who: [], actions: [], where: [], when: [] };

    expect(said({ choices })).toEqual({ kind: "choices", choices });
  });

  it("is code where a text has no choices, searched by what it names", () => {
    const text = `permit (principal == Iam::Bot::"${BOT}", action in [Iam::Action::"bot.host"], resource in Iam::Org::"${ORG}");`;

    expect(said({ body: { kind: "permit", text } })).toEqual({
      kind: "code",
      terms: ["jin", "Acme", "봇 호스팅"],
    });
  });

  it("says a share's document and team by name", () => {
    const team = { type: "Iam::Team", grn: `${ORG}/group/sales` };
    const document = { type: "Iam::Document", grn: DOC };
    const choices = {
      who: [{ within: team }],
      actions: [],
      where: [{ within: document }],
      when: [],
    };

    expect(said({ choices })).toMatchObject({
      choices: { who: [{ entity: team }], where: [{ entity: document }] },
    });
  });

  it("is code, searched by the title, where the list says neither", () => {
    expect(said({ managedBy: "documents", resource: DOC })).toEqual({
      kind: "code",
      terms: ["Plan"],
    });
  });
});

describe("what a sharing setting's rule covers", () => {
  const said = (kind: string, principals: string[], actions: string[]) =>
    ruleSays(
      policy({
        name: "document page view",
        managedBy: "documents",
        resource: DOC,
        documentRule: { kind, principals, actions },
      }),
      named("ko"),
    );
  const ALL = [
    "document.read",
    "document.comment",
    "document.write",
    "document.manage",
  ];

  it("says a share of one page as of that page alone", () => {
    expect(
      said("page-share", [USER], ["document.read", "document.comment"]),
    ).toEqual({
      kind: "role",
      subject: "Ada",
      role: "문서 읽기, 댓글 달기",
      over: "'Plan'만",
    });
  });

  it("says who a page shared to those listed falls on", () => {
    expect(said("listed-only", [], ALL)).toEqual({
      kind: "role",
      subject: "목록에 없는 모두",
      role: "모든 권한",
      over: "Plan",
    });
  });

  it("says whom a bot's home does not forbid", () => {
    expect(said("bot-home", [BOT, USER], ALL)).toEqual({
      kind: "role",
      subject: "jin, Ada 외 모두",
      role: "모든 권한",
      over: "Plan",
    });
  });

  it.each([
    ["a kind", "page-copy", ["document.read"]],
    ["an action", "page-share", ["document.read", "document.print"]],
  ])("says %s it does not know as code", (_, kind, actions) => {
    expect(said(kind, [USER], actions)).toMatchObject({ kind: "code" });
  });
});
