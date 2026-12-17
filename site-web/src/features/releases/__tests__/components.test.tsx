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

  it("says so when nothing is published or the storage is down", () => {
    const { rerender } = render(
      <ReleaseList listing={{ state: "unconfigured" }} />,
    );
    expect(screen.getByRole("status")).toHaveTextContent(
      "No release is published yet.",
    );
    rerender(<ReleaseList listing={{ state: "unreachable" }} />);
    expect(screen.getByRole("status")).toHaveTextContent(/cannot be listed/u);
  });
});

describe("SigningKey", () => {
  it("shows the fingerprint in groups of four", () => {
    render(<SigningKey fingerprint={"ab".repeat(20)} />);
    // Presence: the line is the whole fingerprint, of which the first
    // two groups show the grouping.
    expect(screen.getByText(/^ABAB ABAB/u)).toBeInTheDocument();
  });

  it("links the issue instead of inventing a fingerprint", () => {
    render(<SigningKey />);
    expect(
      screen.getByRole("link", { name: "garamsh/mvmd#952" }),
    ).toHaveAttribute("href", "https://github.com/garamsh/mvmd/issues/952");
  });

  it("shows a check step per package format, in English and Korean", () => {
    render(
      <SigningKey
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
    // And the answer that means genuine, in both languages.
    expect(
      screen.getByText("rpm prints digests signatures OK."),
    ).toBeInTheDocument();
    expect(
      screen.getByText("rpm이 digests signatures OK를 출력합니다."),
    ).toBeInTheDocument();
    expect(screen.getByText(/패키지 확인하기/u)).toBeInTheDocument();
  });
});
