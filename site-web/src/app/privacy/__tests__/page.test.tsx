import { render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import FirstPage from "@/app/privacy/2026-12-21/page";
import SecondPage from "@/app/privacy/2027-01-04/page";
import ThirdPage from "@/app/privacy/2027-01-09/page";
import { NewPrivacy } from "@/app/privacy/_components/new-en";
import { NewPrivacyKo } from "@/app/privacy/_components/new-ko";
import { OldPrivacy } from "@/app/privacy/_components/old-en";
import { OldPrivacyKo } from "@/app/privacy/_components/old-ko";
import FirstKoPage from "@/app/privacy/ko/2026-12-21/page";
import SecondKoPage from "@/app/privacy/ko/2027-01-04/page";
import ThirdKoPage from "@/app/privacy/ko/2027-01-09/page";
import PrivacyKoPage from "@/app/privacy/ko/page";
import PrivacyKoPreviousPage from "@/app/privacy/ko/previous/page";
import PrivacyKoUpcomingPage from "@/app/privacy/ko/upcoming/page";
import PrivacyPage from "@/app/privacy/page";
import PrivacyPreviousPage from "@/app/privacy/previous/page";
import PrivacyUpcomingPage from "@/app/privacy/upcoming/page";

const link = (name: string) => screen.getByRole("link", { name });

/** Where every link of the given name on the screen leads. */
const hrefs = (name: string | RegExp) =>
  screen
    .queryAllByRole("link", { name })
    .map((one) => one.getAttribute("href"));

/** The day of the text a page shows, as its history states it. */
function dayShown(page: React.ReactElement) {
  const { container, unmount } = render(page);
  const text = container.textContent ?? "";
  unmount();
  return /(\d{4}-\d\d-\d\d): (?:the |a )(?:current version|previous version|version to come|past version)/.exec(
    text,
  )?.[1];
}

const shows = (Page: () => React.ReactNode) => {
  try {
    return dayShown(<Page />) ?? "2026-12-21";
  } catch (error) {
    if (String(error).includes("NEXT_REDIRECT")) return "redirect";
    throw error;
  }
};

beforeEach(() => vi.useFakeTimers({ toFake: ["Date"] }));
afterEach(() => vi.useRealTimers());

// Noon of a day in Korea, and the two sides of a midnight there.
const at = (time: string) => vi.setSystemTime(new Date(`${time}+09:00`));

describe.each([
  // when, in use, upcoming, previous
  ["2027-01-02T12:00:00", "2026-12-21", "2027-01-04", "redirect"],
  ["2027-01-03T23:59:59", "2026-12-21", "2027-01-04", "redirect"],
  ["2027-01-04T00:00:00", "2027-01-04", "2027-01-09", "2026-12-21"],
  ["2027-01-08T23:59:59", "2027-01-04", "2027-01-09", "2026-12-21"],
  ["2027-01-09T00:00:00", "2027-01-09", "redirect", "2027-01-04"],
  ["2027-03-01T12:00:00", "2027-01-09", "redirect", "2027-01-04"],
])("the privacy page at %s in Korea", (time, inUse, upcoming, previous) => {
  beforeEach(() => at(time));

  it("serves the edition in use, the next one and the one before", () => {
    expect(shows(PrivacyPage)).toBe(inUse);
    expect(shows(PrivacyUpcomingPage)).toBe(upcoming);
    expect(shows(PrivacyPreviousPage)).toBe(previous);
  });

  it.each([
    ["English", PrivacyPage, "See the new version", "/privacy"],
    ["Korean", PrivacyKoPage, "새 판 보기", "/privacy/ko"],
  ])(
    "links every edition to come from the one in use, in %s",
    (_, Page, name, base) => {
      render(<Page />);

      const days = ["2027-01-04", "2027-01-09"].filter((day) => day > inUse);
      expect(hrefs(name)).toEqual(days.map((day) => `${base}/${day}`));
      for (const day of days) {
        expect(screen.getByText(new RegExp(day))).toBeInTheDocument();
      }
    },
  );
});

describe("two editions to come", () => {
  beforeEach(() => at("2027-01-02T12:00:00"));

  it("dates each at its own address and links its own language", () => {
    const { unmount } = render(<ThirdKoPage />);
    expect(screen.getByText(/시행 예정: 2027-01-09/)).toBeInTheDocument();
    expect(link("English")).toHaveAttribute("href", "/privacy/2027-01-09");
    expect(link("서비스 약관")).toHaveAttribute("href", "/terms/ko/upcoming");
    unmount();

    render(<SecondPage />);
    expect(screen.getByText(/Takes effect: 2027-01-04/)).toBeInTheDocument();
    expect(link("See the current version")).toHaveAttribute("href", "/privacy");
    expect(link("terms")).toHaveAttribute("href", "/terms/upcoming");
  });

  it("keeps the first one in use, with no past version to link", () => {
    render(<PrivacyPage />);

    expect(screen.getByText("Effective: 2026-12-21")).toBeInTheDocument();
    expect(hrefs(/The version of/)).toEqual([]);
  });
});

describe("past versions", () => {
  it("links the one before from the second, while the third is to come", () => {
    at("2027-01-04T00:00:00");

    render(<PrivacyKoPage />);

    expect(link("2026-12-21 시행 판")).toHaveAttribute(
      "href",
      "/privacy/ko/previous",
    );
  });

  it("links every one from the third", () => {
    at("2027-01-09T00:00:00");

    render(<PrivacyPage />);

    expect(hrefs(/The version of/)).toEqual([
      "/privacy/previous",
      "/privacy/2026-12-21",
    ]);
  });

  it.each([
    [
      "the first, in English",
      FirstPage,
      "This is a past version.",
      "2026-12-21",
    ],
    ["the first, in Korean", FirstKoPage, "지난 판입니다.", "2026-12-21"],
    ["the second, in Korean", SecondKoPage, "이전 판입니다.", "2027-01-04"],
    [
      "the previous, in Korean",
      PrivacyKoPreviousPage,
      "이전 판입니다.",
      "2027-01-04",
    ],
  ])("says %s is no longer in use", (_, Page, words, day) => {
    at("2027-01-09T00:00:00");

    render(<Page />);

    expect(screen.getByText(new RegExp(words))).toBeInTheDocument();
    expect(
      screen.getByText(new RegExp(`(Effective|시행일): ${day}`)),
    ).toBeInTheDocument();
  });

  it("has nothing upcoming once the third is in effect", () => {
    at("2027-01-09T00:00:00");

    expect(() => PrivacyKoUpcomingPage()).toThrow("NEXT_REDIRECT");
    render(<ThirdPage />);
    expect(screen.getByText("Effective: 2027-01-09")).toBeInTheDocument();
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
