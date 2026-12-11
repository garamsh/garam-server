import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";

import { ResizableSidebarProvider } from "@/app/console/_components/resizable-sidebar-provider";
import { SidebarResizeHandle } from "@/app/console/_components/sidebar-resize-handle";
import { parseSidebarWidth } from "@/app/console/_components/sidebar-width";
import { useSidebar } from "@garam/design/ui/sidebar";

function State() {
  return <p>{useSidebar().state}</p>;
}

function renderHandle(width = 248) {
  render(
    <ResizableSidebarProvider defaultOpen defaultWidth={width}>
      <State />
      <SidebarResizeHandle />
    </ResizableSidebarProvider>,
  );
  return screen.getByRole("separator", { name: "Resize sidebar" });
}

function drag(handle: HTMLElement, clientX: number) {
  // jsdom has no PointerEvent, so the position rides on a MouseEvent.
  const at = (type: string, x: number) =>
    fireEvent(
      handle,
      new MouseEvent(type, { bubbles: true, button: 0, clientX: x }),
    );
  at("pointerdown", 248);
  at("pointermove", clientX);
  at("pointerup", clientX);
}

describe("the sidebar's resize handle", () => {
  beforeEach(() => {
    document.cookie = "sidebar_width=; max-age=0; path=/";
  });

  it.each([
    [300, "300"],
    [500, "360"],
    [170, "200"],
  ])("dragged to %ipx is %s wide", (x, width) => {
    const handle = renderHandle();

    drag(handle, x);

    expect(handle).toHaveAttribute("aria-valuenow", width);
    expect(document.cookie).toContain(`sidebar_width=${width}`);
  });

  it("collapses the sidebar when dragged left of 150px", () => {
    drag(renderHandle(), 140);

    expect(screen.getByText("collapsed")).toBeInTheDocument();
  });

  it("returns to 248px on a double click", () => {
    const handle = renderHandle(320);

    fireEvent.doubleClick(handle);

    expect(handle).toHaveAttribute("aria-valuenow", "248");
  });

  it("moves 16px per arrow key", () => {
    const handle = renderHandle();

    fireEvent.keyDown(handle, { key: "ArrowRight" });
    expect(handle).toHaveAttribute("aria-valuenow", "264");
    fireEvent.keyDown(handle, { key: "ArrowLeft" });
    fireEvent.keyDown(handle, { key: "ArrowLeft" });
    expect(handle).toHaveAttribute("aria-valuenow", "232");
  });

  it("collapses and shows the sidebar on Ctrl+B", () => {
    renderHandle();

    fireEvent.keyDown(window, { key: "b", ctrlKey: true });
    expect(screen.getByText("collapsed")).toBeInTheDocument();
    fireEvent.keyDown(window, { key: "b", ctrlKey: true });
    expect(screen.getByText("expanded")).toBeInTheDocument();
  });

  it("reads a stored width within its limits", () => {
    expect(parseSidebarWidth(undefined)).toBe(248);
    expect(parseSidebarWidth("nonsense")).toBe(248);
    expect(parseSidebarWidth("900")).toBe(360);
  });
});
