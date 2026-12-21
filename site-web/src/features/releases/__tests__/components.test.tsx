import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { ReleaseList } from "../components/release-list";
import { SigningKey } from "../components/signing-key";

const file = {
  name: "garam-0.1.0-x86_64.pkg.tar.zst",
  product: "garam" as const,
  kind: "arch" as const,
  size: 2097152,
  sha256: "b".repeat(64),
  signature: null,
};

describe("ReleaseList", () => {
  it("lists a release's files with their checksums", () => {
    render(
      <ReleaseList
        locale="en"
        listing={{
          state: "ready",
          baseUrl: "https://dl.example.test",
          releases: [
            {
              version: "0.1.0-rc.1",
              prerelease: true,
              date: "2026-12-12T00:00:00Z",
              files: [file],
            },
          ],
        }}
      />,
    );
    expect(screen.getByText("Pre-release")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: file.name })).toHaveAttribute(
      "href",
      `https://dl.example.test/0.1.0-rc.1/${file.name}`,
    );
    // Presence: the digest follows the "sha256" label in one line.
    expect(screen.getByText(/sha256 b{64}/u)).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Signature" })).toBeNull();
  });

  it("tells a list it cannot read apart from an empty one", () => {
    const { rerender } = render(
      <ReleaseList locale="en" listing={{ state: "unavailable" }} />,
    );
    expect(screen.getByRole("status")).toHaveTextContent(
      "The release list can't be read right now. Try again later.",
    );
    rerender(
      <ReleaseList
        locale="en"
        listing={{
          state: "ready",
          baseUrl: "https://dl.example.test",
          releases: [],
        }}
      />,
    );
    expect(screen.getByRole("status")).toHaveTextContent(
      "No release is published yet.",
    );
  });
});

describe("ReleaseList, the latest release first", () => {
  const release = (version: string) => ({
    version,
    prerelease: true,
    date: "2026-12-12T00:00:00Z",
    files: [
      file,
      { ...file, name: `garam-${version}.rpm`, kind: "rpm" as const },
      { ...file, name: `garam_${version}_amd64.deb`, kind: "deb" as const },
    ],
  });

  it("offers the newest release's packages as one button each and folds the rest", () => {
    render(
      <ReleaseList
        locale="en"
        listing={{
          state: "ready",
          baseUrl: "https://dl.example.test",
          releases: [release("0.1.0-rc.2"), release("0.1.0-rc.1")],
        }}
      />,
    );

    expect(
      screen.getByRole("link", { name: "Debian / Ubuntu (.deb)" }),
    ).toHaveAttribute(
      "href",
      "https://dl.example.test/0.1.0-rc.2/garam_0.1.0-rc.2_amd64.deb",
    );
    expect(
      screen.getByRole("link", { name: "Fedora (.rpm)" }),
    ).toBeInTheDocument();
    // The earlier release sits in a closed fold under its count.
    const fold = screen.getByText("Earlier versions (1)").closest("details");
    expect(fold).not.toHaveAttribute("open");
    expect(fold).toHaveTextContent("0.1.0-rc.1");
    // Each checksum can be copied whole.
    expect(
      screen.getAllByRole("button", { name: "Copy the sha256" }),
    ).toHaveLength(6);
  });

  it("is in Korean on a page served in Korean", () => {
    render(
      <ReleaseList
        locale="ko"
        listing={{
          state: "ready",
          baseUrl: "https://dl.example.test",
          releases: [release("0.1.0-rc.2"), release("0.1.0-rc.1")],
        }}
      />,
    );

    expect(screen.getByText("최신판")).toBeInTheDocument();
    expect(screen.getByText("이전 버전 (1)")).toBeInTheDocument();
  });
});

describe("SigningKey", () => {
  it("shows the fingerprint in groups of four", () => {
    render(
      <SigningKey
        locale="en"
        fingerprint={"ab".repeat(20)}
        keyUrl="https://dl.example.test/signing-key.asc"
      />,
    );
    // Presence: the line is the whole fingerprint, of which the first
    // two groups show the grouping.
    expect(screen.getByText(/^ABAB ABAB/u)).toBeInTheDocument();
  });

  it("links the issue instead of inventing a fingerprint", () => {
    render(
      <SigningKey
        locale="en"
        keyUrl="https://dl.example.test/signing-key.asc"
      />,
    );
    expect(
      screen.getByRole("link", { name: "garamsh/mvmd#952" }),
    ).toHaveAttribute("href", "https://github.com/garamsh/mvmd/issues/952");
  });

  it("shows a check step per package format, in the page's one language", () => {
    render(
      <SigningKey
        locale="en"
        fingerprint={"ab".repeat(20)}
        keyUrl="https://dl.example.test/signing-key.asc"
      />,
    );
    // The key download is named after the storage's address.
    expect(
      screen.getByText(
        /curl -fsSLO https:\/\/dl\.example\.test\/signing-key\.asc/u,
      ),
    ).toBeInTheDocument();
    // One block per format, each with the commands that check it: the
    // .deb's `_gpgorigin` member, the .rpm's header signature, the
    // Arch package's detached `.sig`.
    expect(screen.getByText(/gpg --verify _gpgorigin -/u)).toBeInTheDocument();
    expect(screen.getByText(/rpm -K garam-\*\.rpm/u)).toBeInTheDocument();
    expect(
      screen.getByText(/gpg --verify garam-\*\.pkg\.tar\.zst\.sig/u),
    ).toBeInTheDocument();
    // And the answer that means genuine, in the page's language alone.
    expect(
      screen.getByText("rpm prints digests signatures OK."),
    ).toBeInTheDocument();
    expect(
      screen.queryByText("rpm이 digests signatures OK를 출력합니다."),
    ).toBeNull();
    expect(
      screen.getByRole("heading", { name: "Check a package" }),
    ).toBeInTheDocument();
  });

  it("says the RHEL 10 family needs EPEL and CRB before the rpm installs", () => {
    render(
      <SigningKey
        locale="en"
        fingerprint={"ab".repeat(20)}
        keyUrl="https://dl.example.test/signing-key.asc"
      />,
    );

    expect(
      screen.getByRole("heading", { name: "Install on Rocky and Alma Linux" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/sudo dnf config-manager --set-enabled crb/u),
    ).toBeInTheDocument();
  });

  it("adds the key to pacman's keyring by the fingerprint shown", () => {
    render(
      <SigningKey
        locale="en"
        fingerprint={"ab".repeat(20)}
        keyUrl="https://dl.example.test/signing-key.asc"
      />,
    );

    expect(
      screen.getByText(/sudo pacman-key --add signing-key\.asc/u),
    ).toHaveTextContent(`sudo pacman-key --lsign-key ${"AB".repeat(20)}`);
  });

  it("names the fingerprint by its place where none is published", () => {
    render(
      <SigningKey
        locale="en"
        keyUrl="https://dl.example.test/signing-key.asc"
      />,
    );

    expect(
      screen.getByText(/sudo pacman-key --add signing-key\.asc/u),
    ).toHaveTextContent("sudo pacman-key --lsign-key <fingerprint>");
  });
});
