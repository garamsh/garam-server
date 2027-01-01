// How a connect that ran in another tab tells the tab that started it:
// garam's callback brings that other tab back to the connectors page
// (ADR-0342), which says it here.
const CHANNEL = "garam-connect";

export type ConnectEnd = "connected" | "denied" | "failed";

export type Connected = { org: string; name: string; result: ConnectEnd };

export function sayConnectEnd(said: Connected): void {
  const channel = new BroadcastChannel(CHANNEL);
  channel.postMessage(said);
  channel.close();
}

/** Hears each connect that ends; the answer stops the hearing. */
export function onConnectEnd(hear: (said: Connected) => void): () => void {
  const channel = new BroadcastChannel(CHANNEL);
  channel.onmessage = (event: MessageEvent<Connected>) => hear(event.data);
  return () => channel.close();
}
