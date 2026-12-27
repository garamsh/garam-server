import { act, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import LandingPage from "@/app/(marketing)/page";
import { renderServerComponent } from "@/testing/render";
import { requestHeaders } from "@/testing/setup";

const renderLanding = () => renderServerComponent(LandingPage());

// jsdom lays nothing out, so the observer of the pinned screen's scroll
// is stood in for: a test says which stretch is at the window's top.
let observed: Element[] = [];
let tell: (entries: Partial<IntersectionObserverEntry>[]) => void;

beforeEach(() => {
  observed = [];
  vi.stubGlobal(
    "IntersectionObserver",
    class {
      constructor(callback: IntersectionObserverCallback) {
        tell = (entries) =>
          callback(
            entries as IntersectionObserverEntry[],
            this as unknown as IntersectionObserver,
          );
      }
      observe(target: Element) {
        observed.push(target);
      }
      disconnect() {}
    },
  );
});

afterEach(() => vi.unstubAllGlobals());

const stepHeadings = () =>
  screen.getAllByRole("heading", { level: 2 }).slice(0, 4);

describe("landing page", () => {
  it("says what garam is for in its one top heading", async () => {
    await renderLanding();

    expect(
      screen.getByRole("heading", {
        level: 1,
        name: "Make bots on your PC and work together with them.",
      }),
    ).toBeInTheDocument();
  });

  it("says each step once, in order", async () => {
    await renderLanding();

    expect(stepHeadings().map((h) => h.textContent)).toEqual([
      "Hand work to a bot",
      "Bots hand work to each other",
      "You are asked when you need to decide",
      "Get the result as a document",
    ]);
  });

  it("keeps the drawn app from a screen reader and from the keyboard", async () => {
    const { container } = await renderLanding();

    // Presence: the sample work is in the page, and only inside what is
    // hidden from a screen reader, with nothing there to focus.
    const apps = container.querySelectorAll('[aria-hidden="true"].win');
    expect(apps.length).toBeGreaterThan(0);
    for (const app of apps) {
      expect(app.querySelector("a, button, input, [tabindex]")).toBeNull();
    }
    expect(screen.getByText(/^The garam desktop app/)).toBeInTheDocument();
  });

  it("offers Download in the first screen and again at the end", async () => {
    await renderLanding();

    const links = screen.getAllByRole("link", { name: "Download" });
    expect(links).toHaveLength(2);
    for (const link of links) {
      expect(link).toHaveAttribute("href", "/download");
    }
  });

  it("links the privacy policy beside what garam.sh keeps", async () => {
    await renderLanding();

    expect(
      screen.getByRole("link", { name: "Details in the privacy policy" }),
    ).toHaveAttribute("href", "/privacy");
  });

  it("is in Korean for a browser that asks for Korean", async () => {
    requestHeaders.set("accept-language", "ko-KR,ko;q=0.9,en;q=0.8");
    await renderLanding();

    expect(
      screen.getByRole("heading", {
        level: 1,
        name: "PC에서 봇을 만들고, 봇과 함께 일하세요.",
      }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "자세한 것은 개인정보 처리방침" }),
    ).toHaveAttribute("href", "/privacy/ko");
  });

  it.each([
    ["en", "/en/download", "Download"],
    ["ko", "/ko/download", "내려받기"],
  ])(
    "keeps the language its address names (%s) on the way to the download",
    async (address, href, name) => {
      requestHeaders.set("x-garam-address-locale", address);
      requestHeaders.set("x-garam-locale", address);
      await renderLanding();

      for (const link of screen.getAllByRole("link", { name })) {
        expect(link).toHaveAttribute("href", href);
      }
    },
  );

  it("shows the step whose stretch of the scroll is at the top", async () => {
    await renderLanding();
    const shown = () =>
      stepHeadings()
        .filter((h) => h.parentElement?.classList.contains("on"))
        .map((h) => h.textContent);
    expect(shown()).toEqual([]);

    // The first stretch is the opening screen; the seventh begins the
    // second step's work.
    act(() => tell([{ target: observed[0], isIntersecting: true }]));
    expect(shown()).toEqual([]);
    act(() =>
      tell([
        { target: observed[0], isIntersecting: false },
        { target: observed[6], isIntersecting: true },
      ]),
    );
    expect(shown()).toEqual(["Bots hand work to each other"]);
  });

  it("names no decision record and no identifier format", async () => {
    const { container } = await renderLanding();

    // Presence: an ADR number or a GRN anywhere in the page's text is
    // the builders' vocabulary reaching a first-time visitor.
    expect(container).not.toHaveTextContent(/ADR-\d|\bGRN\b/u);
  });
});
