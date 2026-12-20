import { describe, expect, it } from "vitest";

import { en } from "../en";
import { translator, type MessageKey } from "../index";
import { ko } from "../ko";

// Words that read the same in both languages.
const SAME = new Set([
  "registeredBots.soul",
  "locale.en",
  "agentPage.id",
  "shared.size.kib",
  "shared.size.mib",
  // Mockup 14 keeps these names in English in the Korean screens.
  "cowork.title",
  "cowork.pageTitle",
  "cowork.cards",
  "cowork.table",
  "cowork.addTo",
  "cowork.type.canvas",
  "shell.menu.cowork",
  "shell.cowork.cowork",
  "nav.cowork",
  // A version number reads the same in both.
  "permissions.default.target",
  "audit.versionTo",
  // The CLI is named as its program is.
  "sessions.cli",
  "apps.token.urlHint",
  "apps.page.by",
  "places.op.by",
  "apps.token.originHint",
  // File formats are named as their files are.
  "cowork.export.markdown",
  "cowork.export.pdf",
  "cowork.export.html",
]);

describe("the message catalogue", () => {
  it("words every key in Korean, and in Korean", () => {
    for (const key of Object.keys(en) as (keyof typeof en)[]) {
      expect(ko[key], key).toBeTruthy();
      if (!SAME.has(key)) expect(ko[key], key).toMatch(/[가-힣]/);
    }
  });

  it("keeps the same slots in both languages", () => {
    const slots = (text: string) => text.match(/\{\w+\}/g)?.sort() ?? [];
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
