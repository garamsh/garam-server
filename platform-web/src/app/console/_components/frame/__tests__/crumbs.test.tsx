import { act, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { ConsoleCrumbs, setCrumbLeaf } from "../crumbs";

const at = { path: "/console/orgs/acme/permissions/p-1" };

vi.mock("next/navigation", () => ({
  unstable_rethrow: () => {},
  usePathname: () => at.path,
  useParams: () => ({ org: "acme" }),
  useSearchParams: () => new URLSearchParams(),
  useRouter: () => ({ push: () => {}, prefetch: () => {} }),
  useSelectedLayoutSegments: () => [],
}));

const RULES = "/console/orgs/acme/permissions";

// The crumbs as they stand on the page at `path`.
const goTo = (view: ReturnType<typeof render>, path: string) => {
  at.path = path;
  view.rerender(<ConsoleCrumbs />);
};

describe("console crumbs", () => {
  it("ends with a rule's name at that rule's own pages alone", () => {
    const view = render(<ConsoleCrumbs />);

    act(() => setCrumbLeaf(`${RULES}/p-1`, "Night shift"));

    expect(screen.getByText("Night shift")).toHaveAttribute(
      "aria-current",
      "page",
    );
    expect(screen.getByRole("link", { name: "Permissions" })).toHaveAttribute(
      "href",
      RULES,
    );

    goTo(view, `${RULES}/p-1/new-version`);
    expect(screen.getByText("Night shift")).toBeInTheDocument();

    for (const other of ["/p-2", "/p-10", "/new", "/try", ""]) {
      goTo(view, `${RULES}${other}`);
      expect(screen.queryByText("Night shift")).toBeNull();
    }
  });

  it("keeps a rule's name where another's answer comes late", () => {
    at.path = `${RULES}/p-3`;
    render(<ConsoleCrumbs />);

    act(() => setCrumbLeaf(`${RULES}/p-3`, "Day shift"));
    act(() => setCrumbLeaf(`${RULES}/p-4`, "Weekend"));

    expect(screen.getByText("Day shift")).toBeInTheDocument();
    expect(screen.queryByText("Weekend")).toBeNull();
  });
});
