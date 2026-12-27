import { HttpResponse, http } from "msw";

import { API_URL } from "@/testing/mocks/handlers";

/** `text` as the mock's layout writes it: a line to each comma. */
export function laidOut(text: string): string {
  return text.replaceAll(", ", ",\n  ");
}

/**
 * Answers a check of `org` with the text laid out, as the service does
 * for a text a write takes, and with a problem and no text for one
 * that holds `refused`.
 */
export function answerLayout(refused?: string) {
  return http.post(
    `${API_URL}/v1/orgs/acme/iam-policies/check`,
    async ({ request }) => {
      const { text } = (await request.json()) as { text: string };
      return HttpResponse.json(
        refused !== undefined && text.includes(refused)
          ? { problems: [{ message: "unexpected token" }] }
          : { problems: [], text: laidOut(text) },
      );
    },
  );
}
