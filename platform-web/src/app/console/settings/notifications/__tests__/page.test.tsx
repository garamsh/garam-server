import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import NotificationsPage from "@/app/console/settings/notifications/page";
import { LocaleProvider } from "@/lib/messages/locale-context";

vi.mock("next/navigation", () => ({
  usePathname: () => "/console/settings/notifications",
  useSearchParams: () => new URLSearchParams(),
}));

const read = vi.hoisted(() => vi.fn());
const written = vi.hoisted(() => vi.fn());
vi.mock("@/features/auth/actions", () => ({
  setNotification: written,
}));
vi.mock("@/features/orgs/actions", () => ({ readNotifications: read }));

const ALL_ON = {
  status: "ok",
  notifications: { chats: true, handOffs: true, faults: true, email: false },
} as const;

beforeEach(() => {
  read.mockReset().mockResolvedValue(ALL_ON);
  written.mockReset();
});

function renderPage(locale: "en" | "ko" = "en") {
  return render(
    <LocaleProvider locale={locale}>
      <NotificationsPage />
    </LocaleProvider>,
  );
}

const toggle = (name: string) => screen.getByRole("switch", { name });

describe("the notification settings", () => {
  it("shows what the platform holds for each and writes one change at a time", async () => {
    written.mockResolvedValue({
      status: "ok",
      notifications: { ...ALL_ON.notifications, handOffs: false },
    });
    const user = userEvent.setup();
    renderPage();

    await waitFor(() => expect(toggle("Chats")).toBeChecked());
    expect(toggle("Hand-offs")).toBeChecked();
    expect(
      screen.queryByRole("switch", { name: /email/i }),
      "nothing sends mail yet, so no choice for it is offered",
    ).toBeNull();
    await user.click(toggle("Hand-offs"));

    expect(written).toHaveBeenCalledExactlyOnceWith("handOffs", false);
    await waitFor(() => expect(toggle("Hand-offs")).not.toBeChecked());
  });

  it("keeps every row and says so when they could not be read", async () => {
    read.mockResolvedValue({ status: "unavailable" });
    renderPage();

    expect(
      await screen.findByText("Your notification settings could not be read."),
    ).toBeInTheDocument();
    expect(toggle("Chats")).toBeDisabled();
  });

  it("says they could not be read where the read is rejected", async () => {
    read.mockRejectedValue(new Error("no answer"));
    renderPage();

    expect(
      await screen.findByText("Your notification settings could not be read."),
    ).toBeInTheDocument();
  });

  it("says a change was not saved and keeps what was shown", async () => {
    written.mockResolvedValue({ status: "unavailable" });
    const user = userEvent.setup();
    renderPage();

    await waitFor(() => expect(toggle("Chats")).toBeEnabled());
    await user.click(toggle("Chats"));

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "That change was not saved.",
    );
    expect(toggle("Chats")).toBeChecked();
  });

  it("is worded in Korean", () => {
    renderPage("ko");

    expect(toggle("넘겨받은 일")).toBeInTheDocument();
  });
});
