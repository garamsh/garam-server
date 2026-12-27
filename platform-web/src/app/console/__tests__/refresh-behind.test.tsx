import { render } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  RefreshBehind,
  SHELL_KEPT_MS,
} from "@/app/console/_components/refresh-behind";

const refresh = vi.hoisted(() => vi.fn());
const path = vi.hoisted(() => ({ current: "" }));
vi.mock("next/navigation", () => ({
  useRouter: () => ({ refresh }),
  usePathname: () => path.current,
}));

beforeEach(() => {
  vi.useFakeTimers();
  path.current = "/console/orgs/acme/chat";
});
afterEach(() => {
  vi.useRealTimers();
  refresh.mockClear();
});

function shell() {
  const { rerender } = render(<RefreshBehind />);
  return (to: string) => {
    path.current = to;
    rerender(<RefreshBehind />);
  };
}

describe("RefreshBehind", () => {
  it("reads a screen again once it opened, and not the first one", () => {
    const go = shell();
    expect(refresh).not.toHaveBeenCalled();

    go("/console/orgs/acme/members");
    expect(refresh).toHaveBeenCalledTimes(1);

    go("/console/orgs/acme/members");
    expect(refresh).toHaveBeenCalledTimes(1);
  });

  it.each([
    "/console/orgs/acme/cowork",
    "/console/orgs/acme/cowork/p1",
    "/console/orgs/acme/teams",
    "/console/orgs/acme/skills",
    "/console/orgs/acme/mail",
    "/console/inbox",
  ])("leaves %s to read itself, keeping the other screens", (to) => {
    const go = shell();
    go(to);
    expect(refresh).not.toHaveBeenCalled();
  });

  it("reads the shell around such a screen once it is a minute old", () => {
    const go = shell();
    vi.advanceTimersByTime(SHELL_KEPT_MS);
    go("/console/orgs/acme/cowork");
    expect(refresh).toHaveBeenCalledTimes(1);

    go("/console/orgs/acme/teams");
    expect(refresh).toHaveBeenCalledTimes(1);
  });

  it.each(["trash", "files", "skills"])(
    "reads the Cowork's %s list again, which does not read itself",
    (list) => {
      const go = shell();
      go(`/console/orgs/acme/cowork/${list}`);
      expect(refresh).toHaveBeenCalledTimes(1);
    },
  );
});
