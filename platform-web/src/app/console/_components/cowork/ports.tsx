"use client";

import {
  createContext,
  type ReactNode,
  useContext,
  useMemo,
  useState,
} from "react";

import { createCoworkPort, type WebCoworkPort } from "@/features/orgs/actions";

const Ports = createContext<Map<string, WebCoworkPort> | null>(null);

/**
 * Keeps one port for each organization while the Cowork route is
 * mounted: the shared screens hand an edit the server would not keep to
 * the next opening of its page through the port it was written on.
 */
export function CoworkPorts({ children }: { children: ReactNode }) {
  const [ports] = useState(() => new Map<string, WebCoworkPort>());
  return <Ports.Provider value={ports}>{children}</Ports.Provider>;
}

export function usePort(org: string, timeZone: string): WebCoworkPort {
  const ports = useContext(Ports);
  return useMemo(() => {
    const key = `${org} ${timeZone}`;
    const port = ports?.get(key) ?? createCoworkPort(org, { timeZone });
    ports?.set(key, port);
    return port;
  }, [ports, org, timeZone]);
}
