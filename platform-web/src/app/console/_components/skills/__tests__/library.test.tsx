import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import type { LibraryAt } from "@garam/design/skills/library.tsx";

import { ConsoleSkillLibrary } from "../library";

vi.mock("next/navigation", async () => {
  const { useWindowSearchParams } = await import("@/testing/address");
  return {
    useRouter: () => ({ push: vi.fn() }),
    useSearchParams: useWindowSearchParams,
  };
});
vi.mock("../skills-port", () => ({ useSkillsEnv: () => ({}) }));
vi.mock("../../tasks/open-menu", () => ({ OpenMenu: () => null }));
vi.mock("@garam/design/skills/env.tsx", () => ({
  SkillsProvider: ({ children }: { children: React.ReactNode }) => children,
}));
// The library's list and a skill, as far as moving between them goes.
vi.mock("@garam/design/skills/library.tsx", () => ({
  SkillLibrary: ({
    at,
    go,
  }: {
    at: LibraryAt;
    go: (next: LibraryAt) => void;
  }) =>
    at.view ? (
      <button onClick={() => go({ tab: at.tab })}>Back</button>
    ) : (
      <button
        onClick={() => go({ tab: at.tab, view: { of: "public", id: "a" } })}
      >
        Open
      </button>
    ),
}));

afterEach(() => vi.restoreAllMocks());

it("comes back from a skill to where the window was scrolled", async () => {
  let at = 0;
  vi.spyOn(window, "scrollY", "get").mockImplementation(() => at);
  vi.spyOn(window, "scrollTo").mockImplementation(((
    ...to: [number, number]
  ) => {
    at = to[1];
  }) as typeof window.scrollTo);
  render(<ConsoleSkillLibrary download="http://garam.test/download" />);

  at = 120;
  fireEvent.scroll(window);
  fireEvent.click(screen.getByRole("button", { name: "Open" }));
  expect(at).toBe(0);

  fireEvent.click(screen.getByRole("button", { name: "Back" }));
  await screen.findByRole("button", { name: "Open" });
  expect(at).toBe(120);
});
