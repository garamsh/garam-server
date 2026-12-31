import { HeldFor } from "@garam/design/hooks/use-held";
import { useRead } from "@garam/design/skills/env.tsx";
import { cleanup, render, screen } from "@testing-library/react";
import { useCallback } from "react";
import { afterEach, expect, test, vi } from "vitest";

import { permissionsPort } from "../port";
import { ConsoleEditRule } from "../screens";

vi.mock("next/navigation", () => ({
  unstable_rethrow: () => {},
  useRouter: () => ({ push: () => {} }),
}));
// The editor keeps the text it is given, so that is all it draws here.
vi.mock("@garam/design/permissions/editor.tsx", () => ({
  RuleEditor: ({ rule }: { rule: { text: string } }) => <pre>{rule.text}</pre>,
}));

afterEach(cleanup);
afterEach(() => vi.restoreAllMocks());

const written = (text: string) =>
  ({
    rule: { id: "r1", name: "Rule", effect: "allow" },
    current: 1,
    versions: [{ version: 1, author: "u1", body: { kind: "text", text } }],
    names: { actions: [] },
    mayWrite: true,
  }) as never;

// Holds a read of the rule as the rule's page does.
function Held({ text }: { text: string }) {
  const load = useCallback(async () => written(text), [text]);
  const read = useRead(load, undefined, {
    org: "acme",
    screen: "permissions",
    id: "r1",
  });
  return read.data ? <p>held</p> : null;
}

test("edits the text just read, not the one held from before", async () => {
  const page = render(
    <HeldFor account="ann">
      <Held text="before;" />
    </HeldFor>,
  );
  await screen.findByText("held");
  page.unmount();
  vi.spyOn(permissionsPort, "rule").mockResolvedValue(written("since;"));

  render(
    <HeldFor account="ann">
      <ConsoleEditRule org="acme" rule="r1" />
    </HeldFor>,
  );

  expect(screen.queryByText("before;")).toBeNull();
  expect(await screen.findByText("since;")).toBeDefined();
});
