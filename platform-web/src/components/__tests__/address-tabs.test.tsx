import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { TabsContent, TabsList } from "@garam/design/ui/tabs";

import { AddressTab, AddressTabs } from "../address-tabs";

const draw = () =>
  render(
    <AddressTabs values={["about", "access"]}>
      <TabsList aria-label="Sections">
        <AddressTab value="about">About</AddressTab>
        <AddressTab value="access">Access</AddressTab>
      </TabsList>
      <TabsContent value="about">about panel</TabsContent>
      <TabsContent value="access">access panel</TabsContent>
    </AddressTabs>,
  );

const tab = (name: string) => screen.getByRole("tab", { name });

describe("tabs whose open one is in the address", () => {
  it("are links, and a press moves the address with the panel", async () => {
    draw();
    expect(tab("Access")).toHaveAttribute("href", "/?tab=access");
    expect(tab("About")).toHaveAttribute("href", "/");

    await userEvent.click(tab("Access"));

    expect(window.location.search).toBe("?tab=access");
    expect(screen.getByText("access panel")).toBeVisible();
  });

  it("come back to the tab before on Back", async () => {
    draw();
    await userEvent.click(tab("Access"));

    act(() => window.history.back());

    await waitFor(() => expect(screen.getByText("about panel")).toBeVisible());
    expect(window.location.search).toBe("");
  });

  it("show the tab the address names, as after a reload", () => {
    window.history.replaceState(null, "", "?tab=access");

    draw();

    expect(tab("Access")).toHaveAttribute("aria-selected", "true");
    expect(screen.getByText("access panel")).toBeVisible();
  });

  it("show the first tab for a name that is no tab's", () => {
    window.history.replaceState(null, "", "?tab=secrets");

    draw();

    expect(tab("About")).toHaveAttribute("aria-selected", "true");
    expect(screen.getByText("about panel")).toBeVisible();
  });
});
