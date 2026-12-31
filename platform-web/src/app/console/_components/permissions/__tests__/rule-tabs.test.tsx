import { HeldFor } from "@garam/design/hooks/use-held";
import { act, cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";

import { permissionsPort } from "../port";
import { ConsoleRule } from "../screens";

vi.mock("next/navigation", async () => {
  const address = await import("@/testing/address");
  return {
    unstable_rethrow: () => {},
    useRouter: () => ({ push: () => {} }),
    usePathname: address.useWindowPathname,
    useSearchParams: address.useWindowSearchParams,
  };
});

const PATH = "/console/orgs/acme/permissions/r1";

afterEach(cleanup);
afterEach(() => {
  vi.restoreAllMocks();
  window.history.replaceState(null, "", "/");
});

/** The rule's page as it is drawn at `address`. */
function open(address: string) {
  window.history.replaceState(null, "", address);
  vi.spyOn(permissionsPort, "rule").mockResolvedValue({
    rule: { id: "r1", name: "Rule", effect: "allow" },
    current: 1,
    versions: [
      { version: 1, author: "u1", body: { kind: "text", text: "a;" } },
    ],
    names: { actions: [] },
    mayWrite: true,
  } as never);
  vi.spyOn(permissionsPort, "history").mockResolvedValue({
    items: [],
    names: { actions: [] },
  } as never);
  return render(
    <HeldFor account="ann">
      <ConsoleRule org="acme" rule="r1" />
    </HeldFor>,
  );
}

const tab = (name: RegExp) => screen.findByRole("link", { name });
const current = () =>
  screen
    .getAllByRole("link")
    .find((link) => link.getAttribute("aria-current") === "page")?.textContent;
const at = () => `${window.location.pathname}${window.location.search}`;

test("keeps the rule's open tab in the address, through back and reload", async () => {
  const user = userEvent.setup();
  const page = open(PATH);

  await user.click(await tab(/versions/i));
  expect(at()).toBe(`${PATH}?tab=versions`);
  await user.click(await tab(/history/i));
  expect(at()).toBe(`${PATH}?tab=history`);

  await act(
    () =>
      new Promise<void>((resolve) => {
        window.addEventListener("popstate", () => resolve(), { once: true });
        window.history.back();
      }),
  );
  expect(at()).toBe(`${PATH}?tab=versions`);
  expect(current()).toMatch(/versions/i);

  page.unmount();
  open(`${PATH}?tab=versions`);
  await tab(/versions/i);
  expect(current()).toMatch(/versions/i);
});

test("shows the first tab for a name it does not know", async () => {
  open(`${PATH}?tab=nothing`);
  await tab(/versions/i);
  expect(current()).toMatch(/permissions/i);
});
