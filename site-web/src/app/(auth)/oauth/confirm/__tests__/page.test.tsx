import { screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import ConfirmSignInPage, {
  generateMetadata,
} from "@/app/(auth)/oauth/confirm/page";
import { renderServerComponent } from "@/testing/render";
import { alice, signedOut } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

vi.mock("next/navigation", () => ({
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
}));

const REQUEST = "client_id=mobile&state=s";
const asked = {
  searchParams: Promise.resolve({ request: REQUEST, confirmation: "once" }),
};

const field = (name: string) =>
  document.querySelector<HTMLInputElement>(`input[name="${name}"]`)?.value;

describe("the question a phone app's sign-in waits on", () => {
  it("names the account and sends it back with the answer", async () => {
    await renderServerComponent(ConfirmSignInPage(asked));

    expect(screen.getByText(alice.nickname)).toBeInTheDocument();
    expect(field("request")).toBe(REQUEST);
    expect(field("confirmation")).toBe("once");
    expect(field("account")).toBe(alice.grn);
    const form = document.querySelector("form");
    expect(form?.getAttribute("action")).toBe("/api/oauth/authorize");
    expect(form?.getAttribute("method")).toBe("post");
    const buttons = screen.getAllByRole("button");
    expect(buttons.map((button) => button.getAttribute("value"))).toEqual([
      "approve",
      "cancel",
    ]);
  });

  it("puts the focus on neither button", async () => {
    await renderServerComponent(ConfirmSignInPage(asked));

    expect(document.body).toHaveFocus();
  });

  it("offers another account, coming back to the same request", async () => {
    await renderServerComponent(ConfirmSignInPage(asked));

    const href = screen.getByRole("link", { name: /another account/u });
    const link = new URL(href.getAttribute("href")!, "https://garam.test");
    expect(link.pathname).toBe("/login");
    expect(link.searchParams.get("again")).toBe("1");
    expect(link.searchParams.get("continue")).toBe(
      `/api/oauth/authorize?${REQUEST}`,
    );
  });

  it("hands a browser with no sign-in back to the issuer", async () => {
    server.use(...signedOut());

    await expect(ConfirmSignInPage(asked)).rejects.toThrow(
      `NEXT_REDIRECT:/api/oauth/authorize?${REQUEST}`,
    );
  });

  it("asks no search engine to list it and no link to name it", async () => {
    const metadata = await generateMetadata();

    expect(metadata.robots).toEqual({ index: false, follow: false });
    expect(metadata.referrer).toBe("no-referrer");
  });

  it("is nothing without what it was asked about", async () => {
    await expect(
      ConfirmSignInPage({ searchParams: Promise.resolve({}) }),
    ).rejects.toThrow("NEXT_NOT_FOUND");
  });
});
