/**
 * What a browser calls an answer whose connection broke off, and what
 * React calls one that ended early. No standard gives such an error a
 * name, so its words are all that tells it from a fault of the page's.
 */
const BROKEN_OFF = new Set([
  "network error", // Chromium, part way
  "Failed to fetch", // Chromium, before the answer
  "Error in input stream", // Firefox, part way
  "NetworkError when attempting to fetch resource.", // Firefox, before it
  "Load failed", // Safari
  "The network connection was lost.", // Safari
  "The Internet connection appears to be offline.", // Safari
  "Connection closed.", // React
]);

/**
 * Whether a screen failed because its connection was lost while it was
 * read. An error the server threw carries a `digest` and is not one. A
 * script that did not arrive is one only while the browser is offline:
 * a deploy takes an old one away too.
 */
export function isLostConnection(error: Error): boolean {
  if ("digest" in error) return false;
  return (
    BROKEN_OFF.has(error.message) ||
    (error.name === "ChunkLoadError" && !navigator.onLine)
  );
}

// A connection that is there and breaks again this soon is the reader's
// to try, so a screen that always breaks off is not read without end.
const ONCE_MS = 30_000;
let triedAt = -Infinity;

/**
 * Calls `retry` once as the connection is back: now where the browser is
 * online, and as it next comes online. Answers what stops it.
 */
export function retryOnceBack(retry: () => void): () => void {
  let left = true;
  const again = () => {
    if (!left) return;
    left = false;
    triedAt = performance.now();
    retry();
  };
  window.addEventListener("online", again);
  if (navigator.onLine && performance.now() - triedAt > ONCE_MS) again();
  return () => window.removeEventListener("online", again);
}
