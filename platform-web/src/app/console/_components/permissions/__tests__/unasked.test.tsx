import type { CheckOutcome } from "@garam/design/permissions/model.ts";
import { HeldFor } from "@garam/design/hooks/use-held";
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { permissionsPort, ruleWrites } from "../port";
import { ConsoleEditRule, ConsoleRule } from "../screens";

vi.mock("next/navigation", async () => {
  const address = await import("@/testing/address");
  return {
    unstable_rethrow: () => {},
    useRouter: () => ({ push: () => {} }),
    usePathname: address.useWindowPathname,
    useSearchParams: address.useWindowSearchParams,
  };
});

afterEach(cleanup);
afterEach(() => vi.restoreAllMocks());

const naming = (...actions: string[]) =>
  `permit (principal, action in [${actions
    .map((id) => `Iam::Action::"${id}"`)
    .join(", ")}], resource);`;

// Answers a rule of `text` where the server asks `iam:org.update` and
// does not yet ask `iam:org.member-suspend`.
function stored(text: string, check: CheckOutcome) {
  vi.spyOn(permissionsPort, "rule").mockResolvedValue({
    rule: { id: "r1", name: "Rule", effect: "allow" },
    current: 1,
    versions: [{ version: 1, author: "u1", body: { kind: "text", text } }],
    names: {
      org: { grn: "grn:acme/iam/org/acme", name: "Acme" },
      members: [],
      teams: [],
      bots: [],
      projects: [],
      operators: [],
      installations: [],
      clusters: [],
      actions: ["iam:org.update"],
      catalogue: [],
    },
    mayWrite: true,
  } as never);
  vi.spyOn(ruleWrites, "check").mockReturnValue(async () => check);
}

const SOUND: CheckOutcome = { status: "ok", problems: [] };

const draw = (screens: React.ReactNode) =>
  render(<HeldFor account="ann">{screens}</HeldFor>);

// The remark names the action among its words, so presence is asked.
const REMARK = /Not used yet.*: Suspend members$/;

describe("a rule naming an action nothing asks yet", () => {
  it("is said so on its page, and only of that action", async () => {
    stored(naming("org.update", "org.member-suspend"), SOUND);
    draw(<ConsoleRule org="acme" rule="r1" />);

    expect(await screen.findByText(REMARK)).toBeDefined();
  });

  it("is said so in the editor", async () => {
    stored(naming("org.update", "org.member-suspend"), SOUND);
    draw(<ConsoleEditRule org="acme" rule="r1" />);

    expect(await screen.findByText(REMARK)).toBeDefined();
  });

  it("is not said of a rule whose actions are all asked", async () => {
    stored(naming("org.update", "org.*"), SOUND);
    draw(<ConsoleRule org="acme" rule="r1" />);

    expect((await screen.findAllByText("Rule")).length).toBeGreaterThan(0);
    expect(screen.queryByText(/Not used yet/)).toBeNull();
  });
});
