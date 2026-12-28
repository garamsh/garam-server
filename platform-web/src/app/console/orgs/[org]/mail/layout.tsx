import type { ReactNode } from "react";

import { ScreenHost } from "../../../_components/screen-host";

/** The Inbox read again keeps what is being written on it. */
export default function MailLayout({ children }: { children: ReactNode }) {
  return <ScreenHost>{children}</ScreenHost>;
}
