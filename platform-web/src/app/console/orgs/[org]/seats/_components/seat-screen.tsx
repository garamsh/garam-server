"use client";

import { SeatsProvider } from "@garam/design/seats/env.tsx";
import { SeatsScreen } from "@garam/design/seats/screen.tsx";
import { useMemo } from "react";

import { useTranslator } from "@/lib/messages/locale-context";

import { seatsEnv, seatsPort } from "../../../../_components/seats/seats-port";
import { OpenMenu } from "../../../../_components/tasks/open-menu";

/** The organization's seats, as the desktop draws them too. */
export function SeatScreen({ org, write }: { org: string; write?: string }) {
  const translate = useTranslator();
  const env = useMemo(() => seatsEnv(translate), [translate]);
  return (
    <SeatsProvider env={env}>
      <SeatsScreen
        port={seatsPort}
        org={org}
        write={write}
        lead={<OpenMenu />}
      />
    </SeatsProvider>
  );
}
