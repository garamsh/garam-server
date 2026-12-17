import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import type { RegisteredBot } from "@/features/orgs";

import { BotPlace } from "../_components/bot-place";

const BOT: RegisteredBot = {
  grn: "grn:root/iam/registered-bot/rex",
  name: "Rex",
  state: "active",
  startedBy: "owner",
  owner: { grn: "grn:root/iam/user/ada", name: "Ada" },
  createdAt: "2026-12-01T00:00:00Z",
};

describe("BotPlace", () => {
  it("tells of a member PC that its owner and their bot can open it", () => {
    render(
      <BotPlace
        bot={{ ...BOT, runsOn: "member_pc", isolation: "on_this_pc" }}
        locale="en"
      />,
    );

    expect(
      screen.getByText(
        "Runs on a member PC; the PC owner and their personal bot can open it.",
      ),
    ).toBeInTheDocument();
    expect(screen.getByText("On this PC as is")).toBeInTheDocument();
  });

  it("tells of a cluster that only the organization's admins can enter", () => {
    render(
      <BotPlace
        bot={{ ...BOT, runsOn: "cluster", isolation: "isolated" }}
        locale="en"
      />,
    );

    expect(
      screen.getByText(
        "Runs on a cluster; only the organization's admins can enter.",
      ),
    ).toBeInTheDocument();
    expect(screen.getByText("Isolated")).toBeInTheDocument();
  });

  it("shows a place change since acceptance, and none where there was none", () => {
    const { rerender } = render(
      <BotPlace
        bot={{
          ...BOT,
          runsOn: "cluster",
          placeChangedAt: "2026-12-10T09:00:00Z",
        }}
        locale="en"
      />,
    );
    expect(screen.getByText(/changed after it was accepted/)).toBeVisible();

    rerender(<BotPlace bot={{ ...BOT, runsOn: "cluster" }} locale="en" />);
    expect(screen.queryByText(/changed after it was accepted/)).toBeNull();
  });

  it("says it in Korean", () => {
    render(
      <BotPlace
        bot={{ ...BOT, runsOn: "member_pc", isolation: "isolated" }}
        locale="ko"
      />,
    );

    expect(
      screen.getByText(/PC 소유자와 그의 개인 봇이 열 수 있습니다/),
    ).toBeVisible();
    expect(screen.getByText("격리됨")).toBeVisible();
  });
});

describe("BotPlace with nothing said", () => {
  it("names neither place nor isolation and shows no notice", () => {
    render(<BotPlace bot={BOT} locale="en" />);

    expect(screen.getAllByText("Not said yet")).toHaveLength(2);
    expect(screen.queryByRole("note")).toBeNull();
  });
});
