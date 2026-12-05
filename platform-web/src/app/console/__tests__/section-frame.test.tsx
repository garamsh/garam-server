import { act, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { ReportOrgShell } from "@/app/console/_components/org-shell";
import { SectionFrame } from "@/app/console/_components/section-frame";

const route = vi.hoisted(() => ({ pathname: "/console/orgs" }));

vi.mock("next/navigation", () => ({ usePathname: () => route.pathname }));

async function renderFrame(pathname: string, hidden?: string[]) {
  route.pathname = pathname;
  await act(async () => {
    render(
      <>
        {hidden && <ReportOrgShell org="acme" role={null} hidden={hidden} />}
        <SectionFrame>
          <p>The page</p>
        </SectionFrame>
      </>,
    );
  });
}

function links(name: string) {
  return within(screen.getByRole("navigation", { name }))
    .getAllByRole("link")
    .map((link) => [link.textContent, link.getAttribute("aria-current")]);
}

describe("the frame around a section's page (ADR-0204)", () => {
  it("lists Organization settings beside one of its sections, marking it", async () => {
    await renderFrame("/console/orgs/acme/places");

    expect(links("Organization settings")).toEqual([
      ["General", null],
      ["Places", "page"],
      ["Apps", null],
      ["Permissions", null],
      ["App access", null],
      ["Audit log", null],
    ]);
    expect(screen.getByText("The page")).toBeInTheDocument();
  });

  it("leaves out a setting the server denies the caller", async () => {
    await renderFrame("/console/orgs/acme/settings", ["audit", "apps"]);

    expect(links("Organization settings").map(([label]) => label)).toEqual([
      "General",
      "Places",
      "Permissions",
      "App access",
    ]);
  });

  it("holds People and Teams as tabs of one page", async () => {
    await renderFrame("/console/orgs/acme/teams");

    expect(links("People & teams")).toEqual([
      ["People", null],
      ["Teams", "page"],
    ]);
  });

  it.each([
    "/console/orgs/acme",
    "/console/orgs/acme/agents",
    "/console/orgs/acme/places/field-one",
    "/console/orgs/acme/teams/new",
  ])("leaves %s alone", async (pathname) => {
    await renderFrame(pathname);

    expect(screen.queryByRole("navigation")).toBeNull();
    expect(screen.getByText("The page")).toBeInTheDocument();
  });
});
