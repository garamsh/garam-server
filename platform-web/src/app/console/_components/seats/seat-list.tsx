"use client";

import { useTeamSeats } from "@garam/design/seats/team-seats.tsx";
import { createContext, type ReactNode, useContext, useMemo } from "react";

import { useTranslator } from "@/lib/messages/locale-context";

import { seatsEnv, seatsPort } from "./seats-port";

// The list the Teams screen read for its own seats, where it stands
// around this one.
const Held = createContext<ReactNode | undefined>(undefined);

/** Gives the Teams screen's list of seats to the lists under it. */
export const SeatListProvider = Held.Provider;

/**
 * The organization's seats (garam ADR-0394), shown with its bots. Under
 * the Teams screen it is that screen's list, whose windows the screen
 * draws; elsewhere it reads its own.
 */
export function SeatList({ org }: { org: string }) {
  const held = useContext(Held);
  return held === undefined ? <OwnSeatList org={org} /> : held;
}

function OwnSeatList({ org }: { org: string }) {
  const translate = useTranslator();
  const env = useMemo(() => seatsEnv(translate), [translate]);
  const { list, dialog } = useTeamSeats(env, seatsPort, org);
  return (
    <>
      {list}
      {dialog}
    </>
  );
}
