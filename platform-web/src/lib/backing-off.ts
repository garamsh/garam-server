// The most turns a failing caller sits out before asking again.
const MOST_SKIPPED = 7;

/**
 * What a timer calls in place of `ask`: each failure in a row, a
 * rejection or an answer of false, lets twice as many turns pass before
 * the next question. Called with true, as the reader returns to the tab,
 * it asks at once.
 */
export function backingOff(ask: () => Promise<unknown>) {
  let failures = 0;
  let skip = 0;
  return async (returned = false) => {
    if (!returned && skip > 0) {
      skip -= 1;
      return;
    }
    // Asked at once, a throw taken as a rejection.
    const answered = await new Promise((resolve) => resolve(ask())).then(
      (said) => said !== false,
      () => false,
    );
    failures = answered ? 0 : failures + 1;
    skip = Math.min(2 ** failures - 1, MOST_SKIPPED);
  };
}
