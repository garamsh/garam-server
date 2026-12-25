import { describe, expect, it } from "vitest";

import {
  parsePassword,
  parseUsername,
  PASSWORD_REFUSED,
} from "@garam/platform-sdk-ts/password-credentials";
import { REFUSAL_COPY, refusalCopy } from "@garam/platform-sdk-ts/refusal-copy";

import { FORM_INCOMPLETE, refusalIn } from "../refusal-words";

/** The sentence a parse refused `input` with. */
function refused(parsed: { status: string; message?: string }) {
  expect(parsed.status).toBe("error");
  return parsed.message ?? "";
}

describe("refusalIn", () => {
  it("leaves every sentence as written on an English page", () => {
    expect(refusalIn("en", PASSWORD_REFUSED)).toBe(PASSWORD_REFUSED);
  });

  // Each sentence is read from the SDK as the actions receive it, so a
  // rewording there shows here as an untranslated sentence.
  it.each([
    ["a refused credential", PASSWORD_REFUSED],
    ["a form that arrived short", FORM_INCOMPLETE],
    ["an empty username", refused(parseUsername(""))],
    ["a username with capitals", refused(parseUsername("Sam"))],
    ["a short password", refused(parsePassword("short"))],
    ["too many requests", REFUSAL_COPY.tooManyRequests],
    ["garam not answering", REFUSAL_COPY.unreachable],
    [
      "a username where an address is needed",
      refusalCopy({
        status: 409,
        kind: "failed_precondition",
        message: "",
        reason: "email_required",
      }),
    ],
  ])("says %s in Korean on a Korean page", (_case, sentence) => {
    const korean = refusalIn("ko", sentence);

    expect(korean).not.toBe(sentence);
    expect(korean).toMatch(/[가-힣]/u);
  });

  it("says a long username's own length in Korean", () => {
    const sentence = refused(parseUsername("a".repeat(70)));

    expect(refusalIn("ko", sentence)).toContain("지금 70자입니다");
  });

  it("shows a sentence it has no Korean for as written", () => {
    expect(refusalIn("ko", "Something new.")).toBe("Something new.");
  });
});
