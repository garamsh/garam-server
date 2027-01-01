import { readFileSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";

import { accessLogEn } from "@/lib/messages/access-log.en";
import { accessLogKo } from "@/lib/messages/access-log.ko";

// A denied line says the action that was asked for, so each action of
// the service's schema has words. A group, `<type>.*`, is never asked.
const schema = readFileSync(
  path.resolve(process.cwd(), "../policy/schema/iam.cedarschema"),
  "utf8",
).replace(/\/\/.*$/gm, "");

const asked = [
  ...schema.matchAll(/^\s*action\s+("[^;{]*?)(?:\sin\s|;|\sappliesTo)/gm),
]
  .flatMap((declared) => [...declared[1].matchAll(/"([^"]+)"/g)])
  .map((name) => name[1])
  .filter((name) => !name.endsWith(".*") && !name.startsWith("role-"));

// Each table is read as written: the translator would answer a missing
// word in another language.
describe("a denied line's words", () => {
  it.each([
    ["en", accessLogEn],
    ["ko", accessLogKo],
  ] as const)("names every action, in %s", (_, table) => {
    expect(asked).toContain("org.member-role");
    expect(asked.length).toBeGreaterThan(100);
    expect(
      asked.filter((name) => !(`accessLog.tried.iam:${name}` in table)),
    ).toEqual([]);
  });
});
