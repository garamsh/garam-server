"use client";

import { useTeamSeats } from "@garam/design/seats/team-seats.tsx";
import { createContext, type ReactNode, useContext, useMemo } from "react";

import { useTranslator } from "@/lib/messages/locale-context";

import { seatsEnv, seatsPort } from "./seats-port";

/** The list of seats, and the menu that adds one. */
type Seats = { list: ReactNode; more: ReactNode };

// What the Teams screen read for its own seats, where it stands around
// this one.
const Held = createContext<Seats | undefined>(undefined);

/** Gives the Teams screen's seats to the lists under it. */
export const SeatsProvider = Held.Provider;

/**
 * The organization's seats (garam ADR-0394), for the `SeatList` and
 * `SeatMore` under it. Under the Teams screen they are that screen's,
 * whose windows the screen draws; elsewhere they are read here.
 */
export function OrgSeats({
  org,
  children,
}: {
  org: string;
  children: ReactNode;
}) {
  return useContext(Held) === undefined ? (
    <OwnSeats org={org}>{children}</OwnSeats>
  ) : (
    children
  );
}

function OwnSeats({ org, children }: { org: string; children: ReactNode }) {
  const translate = useTranslator();
  const env = useMemo(() => seatsEnv(translate), [translate]);
  const { list, more, dialog } = useTeamSeats(env, seatsPort, org);
  const seats = useMemo(() => ({ list, more }), [list, more]);
  return (
    <Held.Provider value={seats}>
      {children}
      {dialog}
    </Held.Provider>
  );
}

/** The seats shown with the bots; nothing where there is none. */
export function SeatList() {
  return useContext(Held)?.list ?? null;
}

/** The menu that adds a seat, where the caller may. */
export function SeatMore() {
  return useContext(Held)?.more ?? null;
}
