import { render } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { IntentLink } from "@/app/console/_components/intent-link";

const asked = vi.fn();
vi.mock("next/link", () => ({
  default: (props: { prefetch?: boolean | null }) => {
    asked(props.prefetch);
    return null;
  },
}));

describe("a menu row nobody has reached for", () => {
  it.each(["/console/chat", "/console/inbox?org=acme"])(
    "holds the loading shape of %s",
    (href) => {
      render(<IntentLink href={href}>row</IntentLink>);

      expect(asked).toHaveBeenLastCalledWith(null);
    },
  );

  it.each(["/console/skills", "/console/inbox/x", "/console/orgs/acme/teams"])(
    "asks the server nothing for %s",
    (href) => {
      render(<IntentLink href={href}>row</IntentLink>);

      expect(asked).toHaveBeenLastCalledWith(false);
    },
  );
});
