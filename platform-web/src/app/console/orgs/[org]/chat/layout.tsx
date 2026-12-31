import type { ReactNode } from "react";

import { ScreenHost } from "../../../_components/screen-host";
import { KeepPanel } from "./_components/thread-frame";

/**
 * The panel of a chat stays open from one chat to the next, and a chat
 * read again keeps the box being written in (`ScreenHost`).
 */
export default function ChatLayout({ children }: { children: ReactNode }) {
  return (
    <KeepPanel>
      <ScreenHost>{children}</ScreenHost>
    </KeepPanel>
  );
}
