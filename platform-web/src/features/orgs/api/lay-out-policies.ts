"use server";

import { checkPolicy } from "./check-policy";

/**
 * Cedar texts laid out as the editor's format button lays one out, the
 * `text` a check answers. All of them or none: where one is answered no
 * text, every one is given back as stored, so that two compared differ
 * in what they say and not in how they are laid out.
 */
export async function layOutPolicies(
  org: string,
  kind: "permit" | "guardrail",
  texts: string[],
): Promise<string[]> {
  const laid = await Promise.all(
    texts.map(async (text) => {
      const checked = await checkPolicy(org, { kind, text });
      return checked.status === "ok" ? checked.text : undefined;
    }),
  );
  return laid.every((text) => text !== undefined) ? laid : texts;
}
