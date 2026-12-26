import { http } from "msw";

import { server } from "./setup";

/** How long a held read waits for the one that should be beside it. */
const WAIT_MS = 500;

/**
 * Holds every read of `held` until one of the path `beside` has been
 * asked for, and answers whether it was: a read made only after the
 * held one is answered never is. The held read is then answered as it
 * would have been.
 */
export function askedBeside(held: string, beside: string): () => boolean {
  let arrive: (met: boolean) => void = () => {};
  const arrived = new Promise<boolean>((resolve) => {
    arrive = resolve;
  });
  let met = false;
  server.events.on("request:start", ({ request }) => {
    if (new URL(request.url).pathname.endsWith(beside)) arrive(true);
  });
  server.use(
    http.all(held, async () => {
      met ||= await Promise.race([
        arrived,
        new Promise<boolean>((resolve) =>
          setTimeout(() => resolve(false), WAIT_MS),
        ),
      ]);
    }),
  );
  return () => met;
}
