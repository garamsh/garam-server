/** How long a call of the screens may go unanswered. */
export const CALL_WAIT_MS = 20_000;

/**
 * The call's answer, or a refusal with status 0 once it has waited too
 * long: a screen holds what was sent shut until the call ends.
 */
export function inTime<T>(work: Promise<T>): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    const timer = setTimeout(
      () =>
        reject(Object.assign(new Error("no answer in time"), { status: 0 })),
      CALL_WAIT_MS,
    );
    work.then(resolve, reject).finally(() => clearTimeout(timer));
  });
}
