import { render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  ReportOrgShell,
  forgetOrgShells,
  useMenuOrg,
} from "@/app/console/_components/org-shell";
import { CHOSEN_ORG_COOKIE } from "@/lib/chosen-org";

const route = vi.hoisted(() => ({ pathname: "/console/bots" }));

vi.mock("next/navigation", () => ({
  useSearchParams: () => new URLSearchParams(),
  usePathname: () => route.pathname,
}));

function Menu() {
  return <p>Menu: {useMenuOrg(null) ?? "none"}</p>;
}

/** A layout's report of `org`, read for the cookie where `chosen`. */
function report(org: string, chosen = false) {
  return (
    <ReportOrgShell
      key={`${org} ${chosen}`}
      chosen={chosen}
      org={org}
      name={org}
      user={null}
      role={null}
      hidden={[]}
    />
  );
}

function remembered(): string | undefined {
  return document.cookie
    .split("; ")
    .find((entry) => entry.startsWith(`${CHOSEN_ORG_COOKIE}=`))
    ?.split("=")[1];
}

describe("the organization a tab shows the menu of", () => {
  // The cookie is scoped to the console's own path.
  beforeEach(() => window.history.pushState({}, "", "/console/chat?org=acme"));
  afterEach(() => {
    forgetOrgShells();
    document.cookie = `${CHOSEN_ORG_COOKIE}=; Path=/console; Max-Age=0`;
    window.history.pushState({}, "", "/");
  });

  it("is not moved by what another tab chose", () => {
    const { rerender } = render(
      <>
        {report("acme")}
        <Menu />
      </>,
    );

    rerender(
      <>
        {report("beta", true)}
        <Menu />
      </>,
    );

    expect(screen.getByText("Menu: acme")).toBeInTheDocument();
    expect(remembered()).toBe("acme");
  });

  it("is the cookie's choice in a tab that has shown none", () => {
    render(
      <>
        {report("beta", true)}
        <Menu />
      </>,
    );

    expect(screen.getByText("Menu: beta")).toBeInTheDocument();
  });

  it("is remembered when an address naming it in its query is opened", () => {
    render(report("acme"));

    expect(remembered()).toBe("acme");
  });
});
