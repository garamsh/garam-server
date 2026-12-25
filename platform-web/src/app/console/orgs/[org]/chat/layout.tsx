import type { ReactNode } from "react";

import { KeepPanel } from "./_components/thread-frame";

/** The panel of a chat stays open from one chat to the next. */
export default function ChatLayout({ children }: { children: ReactNode }) {
  return <KeepPanel>{children}</KeepPanel>;
}
