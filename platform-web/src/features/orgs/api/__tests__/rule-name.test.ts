import { describe, expect, it } from "vitest";

import { translator } from "@/lib/messages";

import type { IamPolicy } from "../policies";
import { ruleName, ruleSays, type Named } from "../rule-name";

const ORG = "grn:root/iam/org/acme";
const BOT = `${ORG}/bot/jin`;
const USER = "grn:root/iam/user/u-1";
const DOC = `${ORG}/document/d-1`;
const BLANK = `${ORG}/document/d-2`;

const named = (locale: "en" | "ko"): Named => ({
  t: translator(locale),
  person: () => "Ada",
  thing: (grn) => ({ [ORG]: "Acme", [BOT]: "jin" })[grn],
  app: (slug) =>
    slug === "garam-bot-connector"
      ? translator(locale)("permissions.link.name.clusterProgram")
      : "Notes",
  title: (grn) => ({ [DOC]: "Plan", [BLANK]: "" })[grn],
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
  ["document page editor", "documents"],
  ["document page viewer", "documents"],
  ["document folder editor", "documents"],
  ["document listed only", "documents"],
  ["document bot home", "documents"],
  ["document default viewer", "documents"],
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

    expect(said("document folder editor", "documents")).toBe("폴더 공유");
    expect(said("document default editor", "documents")).toBe(
      "구성원 기본 권한",
    );
    expect(said("garam-bot-connector iam:bot.host", "clusters")).toBe(
      "클러스터 관리 프로그램의 봇 호스팅 권한",
    );
  });

  it("names the document a rule is on, where the reader may see it", () => {
    const said = (name: string, resource: string) =>
      ruleName(policy({ name, managedBy: "documents", resource }), named("ko"));

    expect(said("document page editor", DOC)).toBe("'Plan' 공유");
    expect(said("document folder viewer", DOC)).toBe("'Plan' 폴더 공유");
    expect(said("document listed only", DOC)).toBe("'Plan' 목록에만 보이기");
    expect(said("document bot home", DOC)).toBe("'Plan' 봇 전용");
    expect(said("document page editor", BLANK)).toBe("제목 없는 문서 공유");
    expect(said("document page editor", `${ORG}/document/hidden`)).toBe(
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
      over: "jin 봇",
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

  it("is nothing where the list says neither", () => {
    expect(said({})).toBeUndefined();
  });
});
