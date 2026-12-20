import { render } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { TimeZoneSync } from "@/app/console/_components/time-zone-sync";

const refresh = vi.hoisted(() => vi.fn());
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh }) }));

const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;

afterEach(() => {
  document.cookie = "garam-tz=; path=/; max-age=0";
  refresh.mockClear();
});

describe("TimeZoneSync", () => {
  it("writes the browser's zone and draws the page again", () => {
    render(<TimeZoneSync />);

    expect(document.cookie).toContain(`garam-tz=${encodeURIComponent(zone)}`);
    expect(refresh).toHaveBeenCalledTimes(1);
  });

  it("does nothing where the cookie already names it", () => {
    document.cookie = `garam-tz=${encodeURIComponent(zone)}; path=/`;

    render(<TimeZoneSync />);

    expect(refresh).not.toHaveBeenCalled();
  });
});
