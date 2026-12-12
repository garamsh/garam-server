import { screen } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import PersonPage from "@/app/console/orgs/[org]/people/[person]/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { renderServerComponent } from "@/testing/render";
import {
  API_URL,
  aliceMembership,
  answerPermissionChecks,
} from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  usePathname: () => "/console/orgs/acme/people/alice",
}));

function renderPerson(person = "alice") {
  return renderServerComponent(
    PersonPage({ params: Promise.resolve({ org: "acme", person }) }),
    { wrapper: TooltipProvider },
  );
}

describe("a person's page", () => {
  it("names the person, offers the identifier to copy, and prints no GRN", async () => {
    const { container } = await renderPerson();

    expect(
      screen.getByRole("heading", { level: 1, name: "Alice" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("group", { name: "Member identifier" }),
    ).toHaveTextContent("alice");
    expect(container.textContent).not.toContain("grn:");
  });

  it("carries Your access, asked of garam", async () => {
    await renderPerson();

    const panel = screen.getByRole("region", { name: "Your access" });
    expect(panel).toHaveTextContent("Invite members");
    expect(panel).toHaveTextContent("Your organization role owner");
  });

  it("answers not found for someone the organization does not hold", async () => {
    await expect(renderPerson("nobody")).rejects.toThrow("NEXT_NOT_FOUND");
  });

  it("says a refused list of people rather than not found", async () => {
    server.use(
      http.get(`${API_URL}/orgs/acme/members`, () =>
        HttpResponse.json(
          { kind: "permission_denied", message: "no" },
          { status: 403 },
        ),
      ),
    );

    await renderPerson();

    expect(
      screen.getByText("You can't view this organization's members"),
    ).toBeInTheDocument();
  });

  describe("changing who is in the organization", () => {
    const bob = {
      userGrn: "grn:root/iam/user/bob",
      nickname: "Bob",
      role: "member" as const,
      since: "2026-02-03T04:05:06Z",
    };
    const carol = {
      ...bob,
      userGrn: "grn:root/iam/user/carol",
      nickname: "Carol",
      role: "owner" as const,
    };
    const people = () =>
      server.use(
        http.get(`${API_URL}/orgs/acme/members`, () =>
          HttpResponse.json([aliceMembership, bob, carol]),
        ),
      );
    const button = (name: RegExp) => screen.queryByRole("button", { name });

    it("offers an owner every change to another member", async () => {
      people();

      await renderPerson("bob");

      expect(button(/^Make admin$/)).toBeInTheDocument();
      expect(button(/^Make owner$/)).toBeInTheDocument();
      expect(button(/^Transfer ownership$/)).toBeInTheDocument();
      expect(button(/Remove Bob/)).toBeInTheDocument();
      expect(button(/Leave organization/)).not.toBeInTheDocument();
    });

    it("leaves an owner's role and removal to an owner alone", async () => {
      people();
      server.use(
        answerPermissionChecks((action) =>
          action === "iam:org.delete" ? "deny" : "allow",
        ),
      );

      await renderPerson("carol");

      expect(button(/^Make /)).not.toBeInTheDocument();
      expect(button(/Remove Carol/)).not.toBeInTheDocument();
      // The control: the same caller changes a plain member's role.
      await renderPerson("bob");
      expect(button(/^Make admin$/)).toBeInTheDocument();
      expect(button(/^Make owner$/)).not.toBeInTheDocument();
      expect(button(/Remove Bob/)).toBeInTheDocument();
    });

    it("offers a person their own page's leave and no change of role", async () => {
      people();

      await renderPerson("alice");

      expect(button(/Leave organization/)).toBeInTheDocument();
      expect(button(/^Make /)).not.toBeInTheDocument();
      expect(button(/Remove Alice/)).not.toBeInTheDocument();
    });
  });
});
