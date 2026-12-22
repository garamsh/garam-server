import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { InstallCommand } from "../components/install-command";
import { distroOf, INSTALL_COMMANDS } from "../repository";

describe("InstallCommand", () => {
  it("shows the chosen system's command and copies it", async () => {
    const user = userEvent.setup();
    render(<InstallCommand distro="fedora" locale="en" />);

    expect(screen.getByRole("tab", { name: "Fedora" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    expect(screen.getByText(INSTALL_COMMANDS.fedora)).toBeInTheDocument();

    await user.click(screen.getByRole("tab", { name: "Arch" }));
    await user.click(screen.getByRole("button", { name: "Copy the command" }));

    expect(await navigator.clipboard.readText()).toBe(INSTALL_COMMANDS.arch);
  });
});

describe("the pacman command", () => {
  it("writes pacman's variable and printf's escapes unexpanded", () => {
    expect(INSTALL_COMMANDS.arch).toContain(
      "grep -q '^\\[garam\\]' /etc/pacman.conf",
    );
    expect(INSTALL_COMMANDS.arch).toContain(
      "/garam/arch/$arch\\n' | sudo tee -a",
    );
  });
});

describe("distroOf", () => {
  it.each([
    ["Mozilla/5.0 (X11; Ubuntu; Linux x86_64; rv:140.0)", "debian"],
    ["Mozilla/5.0 (X11; Fedora; Linux x86_64; rv:140.0)", "fedora"],
    ["Mozilla/5.0 (X11; Arch Linux; Linux x86_64)", "arch"],
    ["Mozilla/5.0 (X11; AlmaLinux; Linux x86_64)", "rhel"],
    ["Mozilla/5.0 (X11; Linux x86_64) Chrome/140.0", "debian"],
    [null, "debian"],
  ])("reads %s as %s", (agent, distro) => {
    expect(distroOf(agent)).toBe(distro);
  });
});
