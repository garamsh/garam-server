"use client";

import { useEffect } from "react";

import { sayConnectEnd, type ConnectEnd } from "./connect-result";

/** Tells the tab waiting for this connect how it ended. */
export function SayConnectEnd({
  org,
  name,
  result,
}: {
  org: string;
  name: string;
  result: ConnectEnd;
}) {
  useEffect(() => sayConnectEnd({ org, name, result }), [org, name, result]);
  return null;
}
