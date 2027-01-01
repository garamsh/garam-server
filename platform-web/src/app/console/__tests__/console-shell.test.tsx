import { render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { ConsoleShell } from "@/app/console/_components/console-shell";
import {
  ReportOrgShell,
  forgetOrgShells,
} from "@/app/console/_components/org-shell";
import { env } from "@/env";
import { LocaleProvider } from "@/lib/messages/locale-context";

vi.mock("next/navigation", () => ({
  usePathname: () => "/console/orgs/acme/members",
  useRouter: () => ({ push: () => {} }),
  useSearchParams: () => new URLSearchParams(),
}));

// What the shell keeps beside the frame, none of it drawn here.
vi.mock("@/app/console/_components/cowork/ports", () => ({
  CoworkKeeper: () => null,
}));
vi.mock("@/app/console/_components/held-account", () => ({
  HeldAccount: () => null,
}));
vi.mock("@/app/console/_components/refresh-behind", () => ({
  RefreshBehind: () => null,
}));
vi.mock("@/app/console/_components/sign-out-asking", () => ({
  SignOutAsking: () => null,
}));
vi.mock("@/app/console/_components/terms-line", () => ({
  TermsLine: () => null,
}));
vi.mock("@/app/console/_components/time-zone-sync", () => ({
  TimeZoneSync: () => null,
}));

afterEach(() => {
  env.GARAM_HELP_PAGE = false;
  forgetOrgShells();
});

async function renderShell() {
  render(
    <LocaleProvider locale="en">
      <ReportOrgShell
        org="acme"
        name="Acme"
        user={null}
        role="owner"
        hidden={[]}
      />
      {await ConsoleShell()}
    </LocaleProvider>,
  );
}

describe("the console's Help link", () => {
  it("leads to the site's help page where that is served", async () => {
    env.GARAM_HELP_PAGE = true;
    await renderShell();

    expect(screen.getByRole("link", { name: "Help" })).toHaveAttribute(
      "href",
      new URL("/help", env.GARAM_SITE_URL).href,
    );
  });

  it("is not there where the deployment leaves the page off", async () => {
    await renderShell();

    expect(
      screen.getByRole("navigation", { name: "Console" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: "Help" }),
    ).not.toBeInTheDocument();
  });
});
