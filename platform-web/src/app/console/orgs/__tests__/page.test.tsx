import { screen } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import OrgsPage from "@/app/console/orgs/page";
import { renderServerComponent } from "@/testing/render";
import { API_URL, signedOut } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

// `redirect()` throws a control-flow error the router catches; the
// test only needs to observe where it was sent.
vi.mock("next/navigation", () => ({
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  useRouter: () => ({ push: () => {} }),
}));

describe("organizations page", () => {
  it("lists the caller's organizations and links to each", async () => {
    await renderServerComponent(OrgsPage());

    expect(
      screen.getByRole("heading", { name: "Organizations" }),
    ).toBeInTheDocument();
    // Presence: an organization's card names it and then its slug.
    expect(screen.getByRole("link", { name: /Acme/ })).toHaveAttribute(
      "href",
      "/console/orgs/acme",
    );
    expect(
      screen.getByRole("link", { name: "New organization" }),
    ).toHaveAttribute("href", "/console/orgs/new");
  });

  it("names organizations without their GRN", async () => {
    const { container } = await renderServerComponent(OrgsPage());

    // The control for the search: the listing rendered, so what is
    // absent is the GRN and not the page. Presence: the card names the
    // organization and then its slug.
    expect(screen.getByRole("link", { name: /Acme/ })).toBeInTheDocument();
    expect(container.textContent).not.toContain("grn:");
  });

  // The listing above is the control: there the caller belongs to an
  // organization, and the two ways into one are not offered.
  it("offers to create an organization or join one when the caller belongs to none", async () => {
    const listed = await renderServerComponent(OrgsPage());
    expect(screen.queryByLabelText("Invitation link")).not.toBeInTheDocument();
    listed.unmount();

    server.use(
      http.get(`${API_URL}/v1/orgs`, () =>
        HttpResponse.json({ organizations: [] }),
      ),
    );
    await renderServerComponent(OrgsPage());

    expect(screen.getByText("Create an organization")).toBeInTheDocument();
    expect(screen.getByText("Join an organization")).toBeInTheDocument();
    // One way to create, in the card rather than also in the header.
    expect(screen.getAllByRole("link")).toHaveLength(1);
    expect(
      screen.getByRole("link", { name: "New organization" }),
    ).toHaveAttribute("href", "/console/orgs/new");
    expect(screen.getByLabelText("Invitation link")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Join" })).toBeInTheDocument();
  });

  it("says the API is unreachable rather than reporting no organizations", async () => {
    server.use(http.get(`${API_URL}/v1/orgs`, () => HttpResponse.error()));

    await renderServerComponent(OrgsPage());

    expect(
      screen.getByRole("heading", { name: "Cannot reach the API" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByText("Create an organization"),
    ).not.toBeInTheDocument();
  });

  it("sends a rejected session to the login page, not the error boundary", async () => {
    server.use(...signedOut());

    await expect(renderServerComponent(OrgsPage())).rejects.toThrow(
      "NEXT_REDIRECT:/auth/sign-in",
    );
  });
});
