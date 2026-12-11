import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import DesktopPage from "@/app/(marketing)/desktop/page";

describe("desktop release page", () => {
  it("presents the release under the motto", () => {
    render(<DesktopPage />);

    expect(
      screen.getByRole("heading", {
        level: 1,
        name: "Erase the line between bots and people.",
      }),
    ).toBeInTheDocument();
    for (const name of [
      "Bots with a SOUL",
      "Chat and mail",
      "Rules between bots",
      "Products and processes",
      "Connectors",
      "Documents and automations",
    ]) {
      expect(screen.getByRole("heading", { name })).toBeInTheDocument();
    }
  });

  it("names a process's owner without saying who is a bot", () => {
    render(<DesktopPage />);

    const path = screen.getByRole("figure");
    const steps = within(path).getAllByRole("listitem").slice(0, 3);
    expect(steps.map((step) => step.textContent)).toEqual([
      "Draftwriter",
      "Reviewyou",
      "Publishpublisher",
    ]);
  });

  it("gives the install commands of packaging/README.md", () => {
    render(<DesktopPage />);

    const install = screen
      .getByRole("heading", { name: "Build the package, then install it" })
      .closest("section");
    if (!install) throw new Error("the install section is missing");
    const commands = within(install)
      .getAllByRole("code")
      .map((code) => code.textContent);

    expect(commands).toEqual(
      expect.arrayContaining([
        "git clone https://github.com/garamsh/garam.git\ncd garam\nmake package",
        "sudo apt install ./packaging/out/dist/*.deb",
        "sudo dnf install ./packaging/out/dist/*.rpm",
        "sudo pacman -U ./packaging/out/dist/*.pkg.tar.zst",
      ]),
    );
  });

  it("links the packaging notes and offers no download", () => {
    render(<DesktopPage />);

    expect(
      screen.getByRole("link", { name: "Build and install" }),
    ).toHaveAttribute("href", "#install");
    expect(
      screen.getByRole("link", { name: "Read the packaging notes" }),
    ).toHaveAttribute(
      "href",
      "https://github.com/garamsh/garam/blob/dev/packaging/README.md",
    );
    for (const link of screen.getAllByRole("link")) {
      expect(link.getAttribute("href")).not.toMatch(
        /\.(deb|rpm|zst|AppImage)$/,
      );
    }
  });
});
