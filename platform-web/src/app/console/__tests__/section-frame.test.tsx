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
        {hidden && (
          <ReportOrgShell
            org="acme"
            name={null}
            user={null}
            role={null}
            hidden={hidden}
          />
        )}
        <SectionFrame>
          <p>The page</p>
        </SectionFrame>
      </>,
    );
  });
}

function links(group: string) {
  return within(screen.getByRole("list", { name: group }))
    .getAllByRole("link")
    .map((link) => [link.textContent, link.getAttribute("aria-current")]);
}

describe("the frame around a section's page (ADR-0224)", () => {
  it("lists the visitor's settings, then the organization's, marking the section", async () => {
    await renderFrame("/console/orgs/acme/places");

    expect(links("You")).toEqual([["Sessions", null]]);
    expect(links("Organization")).toEqual([
      ["General", null],
      ["Members", null],
      ["Groups and leads", null],
      ["Projects", null],
      ["Permissions", null],
      ["Places", "page"],
      ["Registered bots", null],
      ["Apps", null],
      ["App access", null],
      ["Audit log", null],
    ]);
    expect(screen.getByText("The page")).toBeInTheDocument();
  });

  it("names the organization whose settings these are", async () => {
    route.pathname = "/console/orgs/acme/settings";
    await act(async () => {
      render(
        <>
          <ReportOrgShell
            org="acme"
            name="Acme Inc"
            user={null}
            role={null}
            hidden={[]}
          />
          <SectionFrame>
            <p>The page</p>
          </SectionFrame>
        </>,
      );
    });

    expect(screen.getByText("Organization · Acme Inc")).toBeInTheDocument();
  });

  it("marks the visitor's group with their initials", async () => {
    route.pathname = "/console/orgs/acme/settings";
    await act(async () => {
      render(
        <>
          <ReportOrgShell
            org="acme"
            name={null}
            user={{ grn: "grn:root/iam/user/alice", nickname: "Alice" }}
            role={null}
            hidden={[]}
          />
          <SectionFrame>
            <p>The page</p>
          </SectionFrame>
        </>,
      );
    });

    expect(screen.getByText("AL")).toBeInTheDocument();
  });

  it("names it by its slug where the name was not read", async () => {
    await renderFrame("/console/orgs/acme/settings", []);

    expect(screen.getByText("Organization · acme")).toBeInTheDocument();
  });

  it("leaves out a setting the server denies the caller", async () => {
    await renderFrame("/console/orgs/acme/settings", ["audit", "apps"]);

    expect(links("Organization").map(([label]) => label)).toEqual([
      "General",
      "Members",
      "Groups and leads",
      "Projects",
      "Permissions",
      "Places",
      "Registered bots",
      "App access",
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
