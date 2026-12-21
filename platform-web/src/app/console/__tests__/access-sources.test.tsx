import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { AccessSources } from "@/app/console/_components/access-sources";
import type { AccessEntry } from "@/features/orgs";
import { acme, engineering, frontend } from "@/testing/mocks/handlers";

const membership: AccessEntry = {
  resourceGrn: acme.grn,
  resourceName: acme.name,
  role: "member",
  source: { kind: "membership", grn: acme.grn, name: acme.name },
  standing: "held",
};

const fromGroup: AccessEntry = {
  resourceGrn: acme.grn,
  resourceName: acme.name,
  role: "admin",
  source: { kind: "group", grn: engineering.grn, name: engineering.name },
  standing: "held",
};

const fromProject: AccessEntry = {
  resourceGrn: frontend.grn,
  resourceName: frontend.name,
  role: "admin",
  source: { kind: "project", grn: frontend.grn, name: frontend.name },
  standing: "held",
};

function rows() {
  return within(screen.getByRole("list")).getAllByRole("listitem");
}

describe("access sources (ADR-0363)", () => {
  it("says where each role comes from and links the group or project it comes through", () => {
    render(
      <AccessSources
        org="acme"
        read={{ status: "ok", data: [membership, fromGroup, fromProject] }}
      />,
    );

    const [direct, group, project] = rows();
    expect(direct).toHaveTextContent("Direct, from the membership");
    expect(within(direct).queryByRole("link")).not.toBeInTheDocument();
    expect(group).toHaveTextContent("From team Engineering");
    expect(within(group).getByRole("link")).toHaveAttribute(
      "href",
      "/console/orgs/acme/teams/eng",
    );
    expect(project).toHaveTextContent("From project Frontend");
    expect(within(project).getByRole("link")).toHaveAttribute(
      "href",
      "/console/orgs/acme/projects/frontend",
    );
    // A guardrail can still forbid what a role permits; the card says so.
    expect(
      screen.getByText(/A guardrail can still forbid what a role permits/),
    ).toBeVisible();
  });

  it("says a bot's role from a group its owner is not in is held back", () => {
    render(
      <AccessSources
        org="acme"
        read={{
          status: "ok",
          data: [{ ...fromGroup, standing: "ownerNotInTeam" }, fromProject],
        }}
      />,
    );

    const [heldBack, held] = rows();
    expect(heldBack).toHaveTextContent(
      "Held back: its owner is not in this team",
    );
    // The control: a role the bot holds says nothing of the kind.
    expect(held).not.toHaveTextContent(/Held back/);
  });

  it.each([
    ["ownerNotInProject", "Held back: its owner is not in this project"],
    ["suspended", "Held back: the member is suspended"],
  ] as const)("says why a %s role is held back", (standing, said) => {
    render(
      <AccessSources
        org="acme"
        read={{
          status: "ok",
          data: [{ ...fromProject, standing }, fromGroup],
        }}
      />,
    );

    const [heldBack, held] = rows();
    expect(heldBack).toHaveTextContent(said);
    expect(held).not.toHaveTextContent(/Held back/);
  });

  it.each([
    ["forbidden", "No policy lets you read this member's roles."],
    ["unreachable", "garam could not be reached, so the roles are not shown."],
  ] as const)("says a %s read rather than no roles", (status, said) => {
    render(<AccessSources org="acme" read={{ status }} />);

    expect(screen.getByText(said)).toBeVisible();
    expect(
      screen.queryByText("No role is held in this organization."),
    ).not.toBeInTheDocument();
  });
});
