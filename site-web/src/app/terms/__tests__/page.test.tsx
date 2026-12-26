import { render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { NewTerms } from "@/app/terms/_components/new-en";
import { NewTermsKo } from "@/app/terms/_components/new-ko";
import TermsKoPage from "@/app/terms/ko/page";
import TermsKoPreviousPage from "@/app/terms/ko/previous/page";
import TermsPage from "@/app/terms/page";
import TermsUpcomingPage from "@/app/terms/upcoming/page";

vi.mock("@/app/_components/legal-dates", () => ({
  EFFECTIVE_DATE: "2030-03-08",
}));

// 00:00 on 8 March in Korea is 15:00 on 7 March in UTC.
const dayBefore = new Date("2030-03-07T14:59:59.999Z");
const theDay = new Date("2030-03-07T15:00:00.000Z");

const link = (name: string) => screen.getByRole("link", { name });

beforeEach(() => vi.useFakeTimers({ toFake: ["Date"] }));
afterEach(() => vi.useRealTimers());

describe("terms page", () => {
  it("shows the terms in use until the effective date", () => {
    vi.setSystemTime(dayBefore);
    render(<TermsKoPage />);

    expect(screen.getByText(/새 판이 2030-03-08부터/)).toBeInTheDocument();
    expect(link("새 판 보기")).toHaveAttribute("href", "/terms/ko/upcoming");
    expect(screen.getByText(/누구나 사용자 이름과/)).toBeInTheDocument();
  });

  it("shows the new terms at upcoming before the date", () => {
    vi.setSystemTime(dayBefore);
    render(<TermsUpcomingPage />);

    expect(screen.getByText(/Takes effect: 2030-03-08/)).toBeInTheDocument();
    expect(link("Privacy")).toHaveAttribute("href", "/privacy/upcoming");
  });

  it("shows the new terms from the effective date", () => {
    vi.setSystemTime(theDay);
    render(<TermsPage />);

    expect(screen.getByText("Effective: 2030-03-08")).toBeInTheDocument();
    expect(
      screen.getByText(/only by an invitation from it/),
    ).toBeInTheDocument();
    expect(link("Privacy")).toHaveAttribute("href", "/privacy");
    expect(link("see the previous version")).toHaveAttribute(
      "href",
      "/terms/previous",
    );
  });

  it("keeps the old terms at previous from the effective date", () => {
    vi.setSystemTime(theDay);
    render(<TermsKoPreviousPage />);

    expect(screen.getByText(/누구나 사용자 이름과/)).toBeInTheDocument();
    expect(link("개인정보 처리방침")).toHaveAttribute(
      "href",
      "/privacy/ko/previous",
    );
  });

  it("has the same parts and points in both languages", () => {
    const shape = (page: React.ReactElement) => {
      const { container, unmount } = render(page);
      const parts = [...container.querySelectorAll("section")].map((part) => [
        part.querySelectorAll("p").length,
        part.querySelectorAll("li").length,
      ]);
      unmount();
      return parts;
    };

    expect(shape(<NewTermsKo at="" />)).toEqual(shape(<NewTerms at="" />));
  });
});
