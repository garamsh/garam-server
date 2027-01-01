import { describe, expect, it } from "vitest";

import { en } from "../en";
import { josa, translator, type MessageKey } from "../index";
import { ko } from "../ko";

// Words that read the same in both languages.
const SAME = new Set([
  "registeredBots.soul",
  // The names of products.
  "card.source.github",
  "shell.ways.google",
  "shell.ways.apple",
  "agentPage.id",
  "shared.size.kib",
  "shared.size.mib",
  "shared.size.gib",
  // What a thing is and the end of its ID, each put in.
  "accessLog.unnamed",
  // A number alone, as the desktop writes it.
  "skills.version",
  // Mockup 14 keeps these names in English in the Korean screens.
  "cowork.title",
  "home.documents.link",
  "cowork.pageTitle",
  "cowork.cards",
  "cowork.table",
  "cowork.addTo",
  "cowork.type.canvas",
  "shell.menu.cowork",
  "shell.cowork.cowork",
  "nav.cowork",
  // Numbers, a name and the marks between them.
  "permissions.rules.range",
  "permissions.rules.view.currentValue",
  "permissions.rules.view.currentDated",
  "audit.versionTo",
  // Only the two slots and the mark between them.
  "audit.action",
  "console.roleOf",
  "accessLog.at",
  // The CLI is named as its program is.
  "sessions.cli",
  // The bots table heads the column as its mockup does.
  "bots.ai",
  "apps.token.urlHint",
  "apps.page.by",
  "places.op.by",
  "apps.token.originHint",
  // File formats are named as their files are.
  "cowork.export.markdown",
  "cowork.export.pdf",
  "cowork.export.html",
  "library.from.github",
  // A character's name, as the desktop writes it.
  "orgBots.lookCharacterLoa",
]);

describe("the message catalogue", () => {
  it("words every key in Korean, and in Korean", () => {
    for (const key of Object.keys(en) as (keyof typeof en)[]) {
      expect(ko[key], key).toBeTruthy();
      if (!SAME.has(key)) expect(ko[key], key).toMatch(/[가-힣]/);
    }
  });

  // What bots connect through is a connector (ADR-0387); "app" names
  // the program on a desktop or a phone, and, as the console says it,
  // the side of the web a person works in (ADR-0466).
  it("calls nothing an app but the program and the way back to it", () => {
    const desktop = new Set([
      "agentPage.new.download",
      "console.deletion.pc",
      "shell.mybots.howto",
      "shell.mybots.download",
      "shell.mybots.deleteLine",
      "seat.request.onDesktop",
      "seat.request.onApp",
      "seat.request.download",
      "seat.approve.older",
      "library.mine.desktop",
      "library.mine.download",
      "shell.backToApp",
      "console.account.other",
      "console.inApp.title",
      "console.inApp.download",
      "slackLink.back",
      "slackLink.startInApp",
    ]);
    const named = (catalogue: Record<string, string>, word: RegExp) =>
      Object.entries(catalogue)
        .filter(([key, text]) => !desktop.has(key) && word.test(text))
        .map(([key]) => key);
    // "앱" alone or before a particle, not inside a word such as 지갑.
    expect(named(ko, /(^|[^가-힣])앱/)).toEqual([]);
    expect(named(en, /\bapps?\b/i)).toEqual([]);
  });

  it("keeps the same slots in both languages", () => {
    // Korean alone puts a particle after a name, in slots of its own.
    const slots = (text: string) =>
      text.match(/\{(?!(ga|eul|wa)\})\w+\}/g)?.sort() ?? [];
    for (const key of Object.keys(en) as (keyof typeof en)[]) {
      expect(slots(ko[key]), key).toEqual(slots(en[key]));
    }
  });

  it("fills a slot", () => {
    expect(
      translator("en")("registeredBots.acceptBody", { version: 3 }),
    ).toContain("version 3");
    expect(
      translator("ko")("registeredBots.acceptBody", { version: 3 }),
    ).toContain("버전 3");
  });

  it("answers a key with no word instead of throwing", () => {
    const missing = "no.such.key" as MessageKey;
    expect(translator("ko")(missing)).toBe("no.such.key");
  });
});

describe("a Korean particle after a slot", () => {
  const t = translator("ko");

  it("takes the form the filled word reads with", () => {
    expect(t("accessLog.roleChanged", { role: "소유자" })).toBe(
      "역할을 소유자로 바꿈",
    );
    expect(t("accessLog.roleChanged", { role: "구성원" })).toBe(
      "역할을 구성원으로 바꿈",
    );
    expect(t("shared.cannotView", { subject: "UI Review R2" })).toBe(
      "UI Review R2를 볼 수 없습니다",
    );
    expect(t("shared.cannotView", { subject: "앱 연결" })).toBe(
      "앱 연결을 볼 수 없습니다",
    );
  });

  it("reads ㄹ as open before (으)로 and a Latin word by its last sound", () => {
    expect(josa("서울", "(으)로")).toBe("로");
    expect(josa("관리자", "(으)로")).toBe("로");
    expect(josa("app", "을(를)")).toBe("을");
    expect(josa("codehub", "을(를)")).toBe("를");
    expect(josa("Room 7", "(으)로")).toBe("로");
    expect(josa("Room 3", "(으)로")).toBe("으로");
  });

  it("leaves no particle in both forms anywhere a slot is followed by one", () => {
    for (const [key, word] of Object.entries(ko)) {
      if (!/\}(을\(를\)|이\(가\)|은\(는\)|과\(와\)|\(으\)로)/.test(word))
        continue;
      const values = Object.fromEntries(
        [...word.matchAll(/\{(\w+)\}/g)].map(([, name]) => [name, "가람"]),
      );
      expect(t(key as MessageKey, values)).not.toMatch(/\([가-힣]+\)/);
    }
  });
});

describe("the role an invitation names", () => {
  const t = translator("ko");

  it.each([
    ["owner", "소유자로"],
    ["admin", "관리자로"],
    ["member", "구성원으로"],
  ] as const)("takes its particle for %s", (role, worded) => {
    const named = { org: "가람", role: t(`invitation.role.${role}`) };
    expect(t("invitation.invited", named)).toBe(
      `가람에 ${worded} 초대받았습니다.`,
    );
    expect(t("invitation.joiningAs", named)).toBe(`${worded} 참여`);
  });
});
