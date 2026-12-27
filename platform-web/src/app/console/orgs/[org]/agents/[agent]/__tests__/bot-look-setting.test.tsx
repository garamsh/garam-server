import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";

import { setBotLook } from "@/features/orgs/actions";
import { LocaleProvider } from "@/lib/messages/locale-context";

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

it("names the picker's rows and choices in Korean", async () => {
  render(
    <LocaleProvider locale="ko">
      <BotLookSetting org="acme" bot="decl-1" grn="grn:acme/iam/bot/decl-1" />
    </LocaleProvider>,
  );
  await userEvent.click(screen.getByRole("button", { name: "모습 바꾸기" }));

  for (const group of ["캐릭터", "색", "머리", "얼굴", "도구"])
    expect(screen.getByRole("group", { name: group })).toBeInTheDocument();
  for (const name of ["Loa", "검토", "안내", "남색", "안전모", "안경", "렌치"])
    expect(screen.getByRole("radio", { name })).toBeInTheDocument();
  expect(screen.getAllByRole("radio", { name: "없음" })).toHaveLength(3);
});
