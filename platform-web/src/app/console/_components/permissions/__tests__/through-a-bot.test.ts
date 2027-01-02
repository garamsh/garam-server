import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { expect, it } from "vitest";

import { THROUGH_A_BOT } from "@garam/design/permissions/model.ts";

it("names the actions the system policy gives a person only through a bot", () => {
  const policy = readFileSync(
    resolve(
      process.cwd(),
      "../policy/system-policies/user-acts-through-a-bot.cedar",
    ),
    "utf8",
  ).replace(/\/\/.*$/gm, "");
  // An action is named again where the policy makes an exception of it.
  const named = [
    ...new Set(
      [...policy.matchAll(/Iam::Action::"([^"]+)"/g)].map(
        ([, name]) => `iam:${name}`,
      ),
    ),
  ];
  expect(named).not.toHaveLength(0);
  expect(named.sort()).toEqual([...THROUGH_A_BOT].sort());
});
