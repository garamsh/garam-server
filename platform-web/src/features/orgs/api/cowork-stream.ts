// An open page's live stream (ADR-0338): the server-sent events that say
// somebody wrote to it. The console keeps no live document, so an event
// is the word to read the page again and its data is left unread.

/**
 * The server writes a line at least every 15 s. A stream silent for this
 * long is no longer connected.
 */
export const STREAM_IDLE_MS = 45_000;
/** The wait before the first and before any later new connection. */
export const RETRY_MIN_MS = 1000;
export const RETRY_MAX_MS = 30_000;

/** The refusals a new connection would only meet again. */
const FINAL = [400, 401, 403, 404];

export interface StreamTold {
  /** The stream is open, and what was written before it may be missed. */
  opened: () => void;
  /** Somebody wrote to the page. */
  wrote: () => void;
  /** An open stream ended, or the server refused one for good. */
  ended: () => void;
}

/**
 * Follows the page until `close`, connecting again when the stream is
 * cut. A hidden tab holds no connection: it has nobody to show the page
 * to, and a browser allows a host few of them at a time.
 */
export function followPage(org: string, page: string, told: StreamTold) {
  const path = `/api/v1/orgs/${encodeURIComponent(org)}/cowork/nodes/${encodeURIComponent(page)}/live/stream`;
  let connection: AbortController | undefined;
  let retry: ReturnType<typeof setTimeout> | undefined;
  let wait = RETRY_MIN_MS;
  let over = false;

  const connect = async () => {
    clearTimeout(retry);
    if (over || connection || document.hidden) return;
    const mine = new AbortController();
    connection = mine;
    let idle: ReturnType<typeof setTimeout> | undefined;
    const alive = () => {
      clearTimeout(idle);
      idle = setTimeout(() => mine.abort(), STREAM_IDLE_MS);
    };
    let up = 0;
    let refused = false;
    try {
      alive();
      const reply = await fetch(new URL(path, window.location.origin), {
        headers: { Accept: "text/event-stream" },
        signal: mine.signal,
      });
      refused = FINAL.includes(reply.status);
      if (reply.ok && reply.body) {
        up = Date.now();
        told.opened();
        await readEvents(reply.body, mine.signal, page, alive, told.wrote);
      }
    } catch {
      // A connection that could not be made or was cut is made again.
    }
    clearTimeout(idle);
    // Closed here, for a hidden tab or for good: nothing follows.
    if (connection !== mine) return;
    connection = undefined;
    if (up || refused) told.ended();
    if (refused) return;
    // One that stayed up was not the fault of the next.
    if (up && Date.now() - up > RETRY_MAX_MS) wait = RETRY_MIN_MS;
    retry = setTimeout(connect, wait * (0.5 + Math.random() / 2));
    wait = Math.min(wait * 2, RETRY_MAX_MS);
  };

  const drop = () => {
    clearTimeout(retry);
    const open = connection;
    connection = undefined;
    open?.abort();
  };
  const seen = () => {
    if (document.hidden) {
      drop();
      told.ended();
    } else {
      wait = RETRY_MIN_MS;
      void connect();
    }
  };
  document.addEventListener("visibilitychange", seen);
  void connect();

  return {
    close() {
      over = true;
      document.removeEventListener("visibilitychange", seen);
      drop();
    },
  };
}

/** Reads the stream to its end, telling of each event that is a write. */
async function readEvents(
  body: ReadableStream<Uint8Array>,
  signal: AbortSignal,
  page: string,
  alive: () => void,
  wrote: () => void,
) {
  const reader = body.getReader();
  // Not every body ends by itself when its request is aborted.
  const stop = () => void reader.cancel().catch(() => {});
  signal.addEventListener("abort", stop);
  const text = new TextDecoder();
  let rest = "";
  let name = "";
  let data = "";
  try {
    while (!signal.aborted) {
      const { value, done } = await reader.read();
      if (done) return;
      alive();
      const lines = (rest + text.decode(value, { stream: true })).split("\n");
      rest = lines.pop()!;
      for (const line of lines) {
        if (line.startsWith("event:")) name = line.slice(6).trim();
        else if (line.startsWith("data:")) data += line.slice(5).trim();
        else if (line === "") {
          if (name === "update" || (name === "page" && about(data, page))) {
            wrote();
          }
          name = data = "";
        }
      }
    }
  } finally {
    signal.removeEventListener("abort", stop);
  }
}

// A `page` event tells of the page or of one under it, whose change
// leaves the page as it was.
function about(data: string, page: string) {
  try {
    return (JSON.parse(data) as { page?: string }).page === page;
  } catch {
    return false;
  }
}
