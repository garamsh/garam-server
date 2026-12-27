"use server";

import type { Choices } from "@garam/design/permissions/model.ts";

import { checkPolicy } from "./check-policy";

/** One laid out text, with its choices where it reads into them. */
export interface LaidOut {
  text: string;
  choices?: Choices;
}

/**
 * Cedar texts laid out as the editor's format button lays one out, the
 * `text` a check answers, each with the choices the same check reads.
 * The texts are laid out all or none: where one is answered no text,
 * every one is given back as stored, so that two compared differ in
 * what they say and not in how they are laid out.
 */
export async function layOutPolicies(
  org: string,
  kind: "permit" | "guardrail",
  texts: string[],
): Promise<LaidOut[]> {
  const checked = await Promise.all(
    texts.map(async (text) => {
      const found = await checkPolicy(org, { kind, text });
      return found.status === "ok" ? found : undefined;
    }),
  );
  const all = checked.every((one) => one?.text !== undefined);
  return texts.map((text, at) => ({
    text: all ? checked[at]!.text! : text,
    choices: checked[at]?.choices,
  }));
}
