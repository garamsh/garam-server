import { render } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { RefreshBehind } from "@/app/console/_components/refresh-behind";

const refresh = vi.hoisted(() => vi.fn());
const path = vi.hoisted(() => ({ current: "/console/orgs/acme/chat" }));
vi.mock("next/navigation", () => ({
  useRouter: () => ({ refresh }),
  usePathname: () => path.current,
}));

describe("RefreshBehind", () => {
  it("reads a screen again once it opened, and not the first one", () => {
    const { rerender } = render(<RefreshBehind />);
    expect(refresh).not.toHaveBeenCalled();

    path.current = "/console/orgs/acme/cowork";
    rerender(<RefreshBehind />);
    expect(refresh).toHaveBeenCalledTimes(1);

    rerender(<RefreshBehind />);
    expect(refresh).toHaveBeenCalledTimes(1);
  });
});
