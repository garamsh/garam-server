import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import type { RegisteredBot } from "@/features/orgs";

import { BotPlace } from "../_components/bot-place";

const BOT: RegisteredBot = {
  grn: "grn:root/iam/registered-bot/rex",
  name: "Rex",
  state: "active",
  owner: { grn: "grn:root/iam/user/ada", name: "Ada" },
  createdAt: "2026-12-01T00:00:00Z",
};

describe("BotPlace", () => {
  it("tells that the bot runs on its owner's PC, which they and their bot can open", () => {
    render(<BotPlace bot={{ ...BOT, isolation: "on_this_pc" }} locale="en" />);

    expect(screen.getByText("Its owner's PC")).toBeInTheDocument();
    expect(
      screen.getByText(
        "Runs on its owner's PC; the owner and their personal bot can open it.",
      ),
    ).toBeInTheDocument();
    expect(screen.getByText("On this PC as is")).toBeInTheDocument();
  });

  it("shows an isolation change since acceptance, and none where there was none", () => {
    const { rerender } = render(
      <BotPlace
        bot={{
          ...BOT,
          isolation: "isolated",
          placeChangedAt: "2026-12-10T09:00:00Z",
        }}
        locale="en"
      />,
    );
    expect(screen.getByText(/changed after it was accepted/)).toBeVisible();

    rerender(<BotPlace bot={{ ...BOT, isolation: "isolated" }} locale="en" />);
    expect(screen.queryByText(/changed after it was accepted/)).toBeNull();
  });

  it("says it in Korean", () => {
    render(<BotPlace bot={{ ...BOT, isolation: "isolated" }} locale="ko" />);

    expect(
      screen.getByText(/소유자와 소유자의 개인 봇이 열 수 있습니다/),
    ).toBeVisible();
    expect(screen.getByText("격리됨")).toBeVisible();
  });
});

describe("BotPlace with no isolation said", () => {
  it("says the isolation is not said yet", () => {
    render(<BotPlace bot={BOT} locale="en" />);

    expect(screen.getByText("Not said yet")).toBeInTheDocument();
  });
});
