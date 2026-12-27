import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";

import { setBotLook } from "@/features/orgs/actions";

import { BotLookSetting } from "../_components/bot-look-setting";

vi.mock("@/features/orgs/actions", () => ({ setBotLook: vi.fn() }));

afterEach(cleanup);

const open = async () => {
  render(
    <BotLookSetting org="acme" bot="decl-1" grn="grn:acme/iam/bot/decl-1" />,
  );
  await userEvent.click(screen.getByRole("button", { name: /change look/i }));
};

it("keeps the look tried on and closes the picker", async () => {
  vi.mocked(setBotLook).mockResolvedValue({ status: "saved" });
  await open();
  await userEvent.click(screen.getByRole("radio", { name: "Rose" }));
  await userEvent.click(screen.getByRole("button", { name: "Save look" }));

  expect(setBotLook).toHaveBeenCalledWith(
    "acme",
    "decl-1",
    expect.objectContaining({ color: "rose" }),
  );
  expect(screen.queryByRole("radio")).not.toBeInTheDocument();
});

it("says a refusal and keeps what was chosen", async () => {
  vi.mocked(setBotLook).mockResolvedValue({ status: "error", message: "No." });
  await open();
  await userEvent.click(screen.getByRole("radio", { name: "Rose" }));
  await userEvent.click(screen.getByRole("button", { name: "Save look" }));

  expect(screen.getByRole("alert")).toHaveTextContent("No.");
  expect(screen.getByRole("radio", { name: "Rose" })).toBeChecked();
});
