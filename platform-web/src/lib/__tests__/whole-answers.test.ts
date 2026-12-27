// @vitest-environment jsdom
import { describe, expect, it } from "vitest";

import { wholeAnswers } from "@/lib/whole-answers";

/** An answer whose connection is lost after its first bytes. */
const cut = () =>
  new Response(
    new ReadableStream({
      start(controller) {
        controller.enqueue(new TextEncoder().encode("0:"));
        controller.error(new TypeError("network error"));
      },
    }),
  );

describe("an answer cut part way", () => {
  it("fails a Server Action's call, and not the drawing after it", async () => {
    window.fetch = async () => cut();
    wholeAnswers();

    await expect(
      window.fetch("/console", { headers: { "next-action": "a" } }),
    ).rejects.toThrow("network error");
  });

  it("is handed on as it streams for every other request", async () => {
    window.fetch = async () => cut();
    wholeAnswers();

    await expect(window.fetch("/reads/chats")).resolves.toBeInstanceOf(
      Response,
    );
  });
});
