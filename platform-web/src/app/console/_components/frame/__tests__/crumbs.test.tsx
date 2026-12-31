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

describe("console crumbs", () => {
  it("ends with the name the page below a row gave, there alone", () => {
    const view = render(<ConsoleCrumbs />);

    act(() => setCrumbLeaf("/console/orgs/acme/permissions/", "Night shift"));

    expect(screen.getByText("Night shift")).toHaveAttribute(
      "aria-current",
      "page",
    );
    expect(screen.getByRole("link", { name: "Permissions" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/permissions",
    );

    at.path = "/console/orgs/acme/permissions";
    view.rerender(<ConsoleCrumbs />);
    expect(screen.queryByText("Night shift")).toBeNull();
  });
});
