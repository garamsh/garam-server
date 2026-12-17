import { describe, expect, it } from "vitest";

import { translator } from "@/lib/messages";
import {
  CONTROL_REFUSAL_KINDS,
  CONTROL_REFUSED,
  CONTROL_UNAVAILABLE,
  CONTROL_UNREADABLE,
  MAPPED_CONTROL_KINDS,
  controlFailureCopy,
} from "@/lib/control-refusal-copy";
import type { ControlOperation } from "@/lib/operation-authority";

const T = translator("en");

function refused(
  status: number,
  kind: string | null,
  operation: ControlOperation = "iam:bot-template.read",
) {
  return controlFailureCopy(
    { status: "refused", refusal: { source: "control", status, kind } },
    operation,
    T,
  );
}

describe("control refusal kinds", () => {
  it("writes a sentence for every documented kind, and for no other", () => {
    // Read non-empty, so an empty pair cannot pass as agreeing.
    expect(CONTROL_REFUSAL_KINDS.length).toBeGreaterThan(0);

    expect([...MAPPED_CONTROL_KINDS].sort()).toEqual(
      [...CONTROL_REFUSAL_KINDS].sort(),
    );
  });
});

describe("controlFailureCopy", () => {
  it("reads a documented kind as its sentence, never as the status's", () => {
    const sentence = refused(
      400,
      "embedding_required",
      "iam:bot-template.publish",
    );

    expect(sentence).toMatch(/needs an embeddings endpoint/);
    // The control: the same status with no kind reads another sentence.
    expect(refused(400, null, "iam:bot-template.publish")).not.toBe(sentence);
  });

  it("lets the operation that asked supply the sentence for a kind", () => {
    const create = refused(400, "embedding_required", "iam:bot.create");

    expect(create).toMatch(/^This template version names a model/);
    expect(create).not.toBe(
      refused(400, "embedding_required", "iam:bot-template.publish"),
    );
  });

  it("reads an undocumented kind as the fixed sentence, not as its status's", () => {
    expect(refused(409, "recovery_open")).toBe(T(CONTROL_REFUSED));
    // The control: 409 with no kind has a sentence of its own.
    expect(refused(409, null)).not.toBe(T(CONTROL_REFUSED));
  });

  it("reads a kind every object answers as undocumented", () => {
    expect(refused(400, "constructor")).toBe(T(CONTROL_REFUSED));
    expect(refused(400, "toString")).toBe(T(CONTROL_REFUSED));
  });

  it("reads a status nothing maps as the fixed sentence", () => {
    expect(refused(418, null)).toBe(T(CONTROL_REFUSED));
    expect(refused(404, null)).not.toBe(T(CONTROL_REFUSED));
  });

  it("reads the contract kind, an outage and an unreadable answer in the console's words", () => {
    expect(refused(503, "garam_contract_unsupported")).toBe(
      T(CONTROL_UNAVAILABLE),
    );
    expect(
      controlFailureCopy(
        { status: "unavailable" },
        "iam:bot.execution-read",
        T,
      ),
    ).toBe(T(CONTROL_UNAVAILABLE));
    expect(
      controlFailureCopy(
        { status: "refused", refusal: { source: "unreadable" } },
        "iam:bot.execution-read",
        T,
      ),
    ).toBe(T(CONTROL_UNREADABLE));
  });

  it("keeps the sentence garam's refused mint was already given", () => {
    expect(
      controlFailureCopy(
        {
          status: "refused",
          refusal: { source: "mint", sentence: "You don't have permission." },
        },
        "iam:bot.create",
        T,
      ),
    ).toBe("You don't have permission.");
  });
});

describe("controlFailureCopy in Korean", () => {
  it("words a documented kind in Korean", () => {
    const sentence = controlFailureCopy(
      {
        status: "refused",
        refusal: { source: "control", status: 400, kind: "embedding_required" },
      },
      "iam:bot-template.publish",
      translator("ko"),
    );

    expect(sentence).toMatch(/임베딩 엔드포인트/);
  });
});
