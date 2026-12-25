import { expect, type APIRequestContext } from "@playwright/test";

/** The mailbox `make -C site-web e2e-email` names: mailpit's HTTP API. */
const MAILBOX_URL = process.env.GARAM_E2E_MAILBOX_URL ?? "";

/**
 * The code in the `nth` mail to `address`, counted from 1, once that
 * mail is in. `address` is the test's own, so no other mail is counted.
 */
export async function mailedCode(
  request: APIRequestContext,
  address: string,
  nth: number,
): Promise<string> {
  const query = new URLSearchParams({ query: `to:"${address}"` });
  let ids: string[] = [];
  await expect
    .poll(async () => {
      const found = await request.get(`${MAILBOX_URL}/api/v1/search?${query}`);
      const { messages } = (await found.json()) as {
        messages: { ID: string }[];
      };
      ids = messages.map((message) => message.ID);
      return ids.length;
    })
    .toBe(nth);
  // The newest comes first.
  const mail = await request.get(`${MAILBOX_URL}/view/${ids[0]}.txt`);
  const code = /Your code: (\d{4} \d{4})/u.exec(await mail.text())?.[1];
  expect(code, "the mail carries a code").toBeDefined();
  return code!;
}
