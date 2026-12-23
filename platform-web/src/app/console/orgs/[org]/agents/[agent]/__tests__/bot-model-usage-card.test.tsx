import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { BotModelUsageCard } from "@/app/console/orgs/[org]/agents/[agent]/_components/bot-model-usage-card";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { translator } from "@/lib/messages";

const bot = "grn:acme/iam/bot/1c3d5e7f90a2b4c6";
const t = translator("en");

function renderCard(usage: Parameters<typeof BotModelUsageCard>[0]["usage"]) {
  return render(
    <TooltipProvider>
      <BotModelUsageCard usage={usage} bot={bot} t={t} locale="en" />
    </TooltipProvider>,
  );
}

describe("bot model usage card (garam#3103)", () => {
  it("says one request and one token as one", () => {
    renderCard({
      status: "ok",
      data: {
        period: "2026-12-01",
        models: [
          {
            bot,
            route: "anthropic",
            model: "claude-sonnet",
            requests: 1,
            inputTokens: 1,
            outputTokens: 1,
            refused: 0,
            limits: 0,
          },
        ],
      },
    });
    expect(
      screen.getByText("1 request, 1 token in, 1 token out, 0 refused"),
    ).toBeVisible();
  });

  it("shows this bot's lines alone, in the desktop's words, and a limit reached", () => {
    renderCard({
      status: "ok",
      data: {
        period: "2026-12-01",
        models: [
          {
            bot,
            route: "anthropic",
            model: "claude-sonnet",
            requests: 1200,
            inputTokens: 34000,
            outputTokens: 5600,
            refused: 2,
            limits: 1,
            lastLimitAt: "2026-12-18T10:00:00Z",
          },
          {
            bot: "grn:acme/iam/bot/other",
            route: "openai",
            model: "gpt",
            requests: 9,
            inputTokens: 9,
            outputTokens: 9,
            refused: 0,
            limits: 0,
          },
        ],
      },
    });
    expect(
      screen.getByText("claude-sonnet through anthropic"),
    ).toBeInTheDocument();
    expect(
      screen.getByText(
        "1,200 requests, 34,000 tokens in, 5,600 tokens out, 2 refused",
      ),
    ).toBeInTheDocument();
    expect(screen.getByText(/reached a limit 1 time,/)).toBeInTheDocument();
    expect(screen.queryByText(/gpt through openai/)).not.toBeInTheDocument();
    expect(screen.getByText(/never counts toward a plan/)).toBeInTheDocument();
  });

  it("says when nothing was used, and when the read was refused or did not answer", () => {
    const { unmount } = renderCard({
      status: "ok",
      data: { period: "2026-12-01", models: [] },
    });
    expect(
      screen.getByText("This bot has used no model this month."),
    ).toBeInTheDocument();
    unmount();
    const refused = renderCard({ status: "forbidden" });
    expect(
      screen.getByText("Model usage is not shown to you."),
    ).toBeInTheDocument();
    refused.unmount();
    renderCard({ status: "unreachable" });
    expect(
      screen.getByText("garam could not read this bot's model usage."),
    ).toBeInTheDocument();
  });
});
