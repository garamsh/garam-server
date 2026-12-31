import { render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import FirstPage from "@/app/privacy/2026-12-21/page";
import { NewPrivacy } from "@/app/privacy/_components/new-en";
import { NewPrivacyKo } from "@/app/privacy/_components/new-ko";
import { OldPrivacy } from "@/app/privacy/_components/old-en";
import { OldPrivacyKo } from "@/app/privacy/_components/old-ko";
import FirstKoPage from "@/app/privacy/ko/2026-12-21/page";
import PrivacyKoPage from "@/app/privacy/ko/page";
import PrivacyKoPreviousPage from "@/app/privacy/ko/previous/page";
import PrivacyKoUpcomingPage from "@/app/privacy/ko/upcoming/page";
import PrivacyPage from "@/app/privacy/page";
import PrivacyPreviousPage from "@/app/privacy/previous/page";
import PrivacyUpcomingPage from "@/app/privacy/upcoming/page";

vi.mock("@/app/_components/legal-dates", () => ({
  EFFECTIVE_DATE: "2000-01-01",
  PRIVACY_EFFECTIVE_DATE: "2030-03-08",
  PRIVACY_EDITIONS: ["2026-12-21", "2027-01-04", "2030-03-08"],
}));

// 00:00 on 8 March in Korea is 15:00 on 7 March in UTC.
const dayBefore = new Date("2030-03-07T14:59:59.999Z");
const theDay = new Date("2030-03-07T15:00:00.000Z");

const link = (name: string) => screen.getByRole("link", { name });

beforeEach(() => vi.useFakeTimers({ toFake: ["Date"] }));
afterEach(() => vi.useRealTimers());

describe("privacy page until the effective date", () => {
  beforeEach(() => vi.setSystemTime(dayBefore));

  it("shows the text in use, the date and the way to the new one", () => {
    render(<PrivacyPage />);

    expect(screen.getByText(/takes effect on 2030-03-08/)).toBeInTheDocument();
    expect(link("See the new version")).toHaveAttribute(
      "href",
      "/privacy/upcoming",
    );
    expect(
      screen.getByText(/sign in with Google, Google handles/),
    ).toBeInTheDocument();
    expect(link("terms")).toHaveAttribute("href", "/terms");
  });

  it("shows the new text at upcoming, linked in its own edition", () => {
    render(<PrivacyKoUpcomingPage />);

    expect(screen.getByText(/시행 예정: 2030-03-08/)).toBeInTheDocument();
    expect(link("English")).toHaveAttribute("href", "/privacy/upcoming");
    expect(link("서비스 약관")).toHaveAttribute("href", "/terms/ko/upcoming");
  });

  it("has no previous version yet", () => {
    expect(() => PrivacyPreviousPage()).toThrow("NEXT_REDIRECT");
    expect(() => PrivacyKoPreviousPage()).toThrow("NEXT_REDIRECT");
  });
});

describe("privacy page from the effective date", () => {
  beforeEach(() => vi.setSystemTime(theDay));

  it("shows the new text with its date and the previous version", () => {
    render(<PrivacyKoPage />);

    expect(screen.getByText("시행일: 2030-03-08")).toBeInTheDocument();
    expect(link("이전 판 보기")).toHaveAttribute(
      "href",
      "/privacy/ko/previous",
    );
  });

  it("keeps the old text at previous", () => {
    render(<PrivacyKoPreviousPage />);

    expect(
      screen.getByText(/그 로그인은 Google이 처리합니다/),
    ).toBeInTheDocument();
    expect(link("지금의 판 보기")).toHaveAttribute("href", "/privacy/ko");
    expect(link("서비스 약관")).toHaveAttribute("href", "/terms/ko");
  });

  it("has nothing upcoming any more", () => {
    expect(() => PrivacyUpcomingPage()).toThrow("NEXT_REDIRECT");
    expect(() => PrivacyKoUpcomingPage()).toThrow("NEXT_REDIRECT");
  });
});

describe("past versions", () => {
  const past = () =>
    screen
      .queryAllByRole("link", { name: /The version of/ })
      .map((one) => one.getAttribute("href"));

  it("links the ones before the one in use, before the date", () => {
    vi.setSystemTime(dayBefore);

    render(<PrivacyPage />);

    expect(past()).toEqual(["/privacy/2026-12-21"]);
  });

  it("links every one from the new text", () => {
    vi.setSystemTime(theDay);

    render(<PrivacyPage />);

    expect(past()).toEqual(["/privacy/previous", "/privacy/2026-12-21"]);
  });

  it("links every one in Korean", () => {
    vi.setSystemTime(theDay);

    render(<PrivacyKoPage />);

    expect(link("2027-01-04 시행 판")).toHaveAttribute(
      "href",
      "/privacy/ko/previous",
    );
    expect(link("2026-12-21 시행 판")).toHaveAttribute(
      "href",
      "/privacy/ko/2026-12-21",
    );
  });

  it.each([
    ["English", FirstPage, "Effective: 2026-12-21"],
    ["Korean", FirstKoPage, "시행일: 2026-12-21"],
  ])("serves the first one in %s", (_, Page, day) => {
    render(<Page />);

    expect(screen.getByText(day)).toBeInTheDocument();
  });
});

describe("the way home", () => {
  it.each([
    ["English", NewPrivacy, "Back to the home page", "/en"],
    ["Korean", NewPrivacyKo, "첫 화면으로", "/ko"],
  ])("stays in %s", (_, Text, name, home) => {
    render(<Text at="" />);

    expect(link(name)).toHaveAttribute("href", home);
  });
});

describe("new privacy text", () => {
  it("says what a Google sign-in keeps and that no model key is received", () => {
    render(<NewPrivacy at="" />);

    expect(
      screen.getByRole("heading", { level: 1, name: "Privacy" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/keeps your Google account ID/),
    ).toBeInTheDocument();
    expect(screen.getByText(/Your photo is not read/)).toBeInTheDocument();
    expect(
      screen.getByText(/garam does not receive your model API keys/),
    ).toBeInTheDocument();
  });

  it("says what is kept of a profile photo and for how long", () => {
    render(<NewPrivacy at="" />);

    expect(
      screen.getByText(/Your profile photo, if you add one/),
    ).toHaveTextContent(/is not sent to garam/);
    expect(
      screen.getByText(/removed from the store within a day/),
    ).toBeInTheDocument();
  });

  it("says an address is kept only as a hash", () => {
    render(<NewPrivacy at="" />);

    expect(
      screen.getByText(/keeps a hash of an address, never the address/),
    ).toBeInTheDocument();
  });

  it("says when a deleted account is erased and what an only owner does", () => {
    render(<NewPrivacy at="" />);

    expect(
      screen.getByText(/After 7 days garam permanently deletes/),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/only owner of an organization, you cannot delete/),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/in backups for up to 70 more days/),
    ).toBeInTheDocument();
  });

  it("lists each cookie garam sets", () => {
    render(<NewPrivacy at="" />);

    for (const name of [
      "garam_session",
      "garam_known",
      "garam_sign_in",
      "garam_oauth_state",
      "garam_oauth_verifier",
      "garam_oauth_nickname",
      "__Host-garam_held_sign_in",
      "garam_sign_in_address",
      "garam_preview",
      "garam_org",
      "garam-locale",
      "garam-tz",
      "garam-terms-closed",
      "garam-sign-in-changes-closed",
    ]) {
      expect(
        screen.getByRole("cell", {
          name: new RegExp(`(^|, )${name}(,|$)`),
        }),
      ).toBeInTheDocument();
    }
  });

  it("has the same parts, points and rows in both languages", () => {
    const shape = (page: React.ReactElement) => {
      const { container, unmount } = render(page);
      const parts = [...container.querySelectorAll("section")].map((part) => [
        part.querySelectorAll("p").length,
        part.querySelectorAll("li").length,
        part.querySelectorAll("tr").length,
      ]);
      unmount();
      return parts;
    };

    expect(shape(<NewPrivacyKo at="" />)).toEqual(shape(<NewPrivacy at="" />));
    expect(shape(<OldPrivacyKo at="" />)).toEqual(shape(<OldPrivacy at="" />));
  });
});
