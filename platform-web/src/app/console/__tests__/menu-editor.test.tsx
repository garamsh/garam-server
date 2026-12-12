import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Bot, Settings } from "lucide-react";
import { useState } from "react";
import { describe, expect, it } from "vitest";

import { MenuEditor } from "@/app/console/_components/menu-editor";
import type { MenuPrefs } from "@/app/console/_components/menu-prefs";
import type { MenuEntry } from "@/app/console/_components/navigation";
import { SidebarProvider } from "@garam/design/ui/sidebar";

const ENTRIES: readonly MenuEntry[] = [
  { id: "first", label: "First", icon: Bot, sections: ["agents"] },
  { id: "second", label: "Second", icon: Settings, sections: ["settings"] },
  { id: "third", label: "Third", icon: Bot, sections: ["agents"] },
];

/** The editor over the entries in the order its prefs give them. */
function Harness() {
  const [prefs, setPrefs] = useState<MenuPrefs>({
    order: ENTRIES.map((entry) => entry.id),
    hidden: [],
  });
  const ordered = prefs.order.flatMap(
    (id) => ENTRIES.find((entry) => entry.id === id) ?? [],
  );
  return (
    <SidebarProvider>
      <MenuEditor
        entries={ordered}
        prefs={prefs}
        onChange={setPrefs}
        onReset={() => undefined}
        onDone={() => undefined}
      />
    </SidebarProvider>
  );
}

function labels() {
  return within(screen.getByRole("list", { name: "Edit menu" }))
    .getAllByRole("listitem")
    .map((row) => row.textContent);
}

describe("menu editor", () => {
  it("moves an entry with the arrow buttons", async () => {
    const user = userEvent.setup();
    render(<Harness />);

    await user.click(screen.getByRole("button", { name: "Move Third up" }));

    expect(labels()).toEqual(["First", "Third", "Second"]);
  });

  it("reorders an entry dropped onto another", () => {
    render(<Harness />);
    const rows = screen.getAllByRole("listitem");

    fireEvent.dragStart(rows[2]);
    fireEvent.drop(rows[0]);

    expect(labels()).toEqual(["Third", "First", "Second"]);
  });

  it("keeps the keyboard on a move that has nowhere to go", async () => {
    const user = userEvent.setup();
    render(<Harness />);

    const up = screen.getByRole("button", { name: "Move Second up" });
    up.focus();
    await user.keyboard("{Enter}{Enter}");

    const moved = screen.getByRole("button", { name: "Move Second up" });
    expect(moved).toHaveAttribute("aria-disabled", "true");
    expect(moved).toHaveFocus();
  });
});
