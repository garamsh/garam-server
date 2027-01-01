import { readFileSync } from "node:fs";
import path from "node:path";
import { describe, expect, it, vi } from "vitest";

import { worded } from "@/app/console/orgs/[org]/audit/_components/words";
import { translator } from "@/lib/messages";

vi.mock("server-only", () => ({}));

// A denied line says the action that was asked for, so each action of
// the service's schema has words. A group, `<type>.*`, is never asked.
const schema = readFileSync(
  path.resolve(process.cwd(), "../policy/schema/iam.cedarschema"),
  "utf8",
).replace(/\/\/.*$/gm, "");

const asked = [...schema.matchAll(/^\s*action\s+("[^;{]*?)(?:\sin\s|;|\sappliesTo)/gm)]
  .flatMap((declared) => [...declared[1].matchAll(/"([^"]+)"/g)])
  .map((name) => name[1])
  .filter((name) => !name.endsWith(".*") && !name.startsWith("role-"));

describe("a denied line's words", () => {
  it.each(["en", "ko"] as const)("names every action, in %s", (locale) => {
    const t = translator(locale);
    expect(asked).toContain("org.member-role");
    expect(asked.length).toBeGreaterThan(100);
    expect(
      asked.filter(
        (name) => worded(t, `accessLog.tried.iam:${name}`) === undefined,
      ),
    ).toEqual([]);
  });
});
