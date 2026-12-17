import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { TooltipProvider } from "@garam/design/ui/tooltip";

import { RegisteredBotTable } from "../_components/registered-bot-table";
import { ACTIVE, REQUESTED } from "./fixtures";

function renderTable(
  bots: (typeof ACTIVE)[],
  locale: "en" | "ko" = "en",
  empty = "Nothing here.",
) {
  return render(
    <TooltipProvider>
      <RegisteredBotTable
        org="acme"
        bots={bots}
        locale={locale}
        label="Bots"
        empty={empty}
      />
    </TooltipProvider>,
  );
}

describe("RegisteredBotTable", () => {
  it("shows each bot's state, isolation and the way into its review", () => {
    renderTable([ACTIVE, REQUESTED]);

    const rex = screen.getByRole("row", { name: /Rex/ });
    expect(within(rex).getByText("Active")).toBeInTheDocument();
    expect(within(rex).getByText("On this PC as is")).toBeInTheDocument();
    expect(within(rex).getByRole("link", { name: "Review" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/registered-bots/rex",
    );

    const ivy = screen.getByRole("row", { name: /Ivy/ });
    expect(within(ivy).getByText("Requested")).toBeInTheDocument();
    expect(within(ivy).getByText("Isolated")).toBeInTheDocument();
  });

  it("shows an isolation change since acceptance in its own column", () => {
    renderTable([{ ...ACTIVE, placeChangedAt: "2026-12-10T09:00:00Z" }]);

    expect(
      within(screen.getByRole("row", { name: /Rex/ })).getByText(/2026/, {
        selector: "time",
      }),
    ).toBeInTheDocument();
  });

  it("says what it holds when it holds none", () => {
    renderTable([], "en", "No bot is registered with this organization.");

    expect(
      screen.getByText("No bot is registered with this organization."),
    ).toBeInTheDocument();
  });

  it("is in Korean when the request is", () => {
    renderTable([ACTIVE], "ko");

    expect(screen.getByText("이 PC에서 그대로 실행")).toBeInTheDocument();
    expect(screen.getByText("활성")).toBeInTheDocument();
  });
});
