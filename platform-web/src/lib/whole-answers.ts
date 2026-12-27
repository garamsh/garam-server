/**
 * Hands Next.js a Server Action's answer only once all of it has
 * arrived. The answer streams the page drawn again after the write, and
 * a connection lost part way would otherwise surface while that page is
 * rendered, taking the whole screen; here it fails the call instead,
 * which its caller answers (`lib/unsent-action.ts`).
 */
export function wholeAnswers() {
  const send = window.fetch.bind(window);
  window.fetch = async (input, init) => {
    const answer = await send(input, init);
    if (!isAction(init)) return answer;
    return new Response(await answer.arrayBuffer(), answer);
  };
}

/** Whether a request is a Server Action call, by the header Next sets. */
export function isAction(init: RequestInit | undefined): boolean {
  return new Headers(init?.headers).has("next-action");
}
