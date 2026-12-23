import { HttpResponse, http } from "msw";
import { Blob as NodeBlob } from "node:buffer";

import { describe, expect, it, vi } from "vitest";

import { answerCowork, coworkPage } from "@/testing/mocks/cowork";
import { server } from "@/testing/setup";

import { createFilePort } from "../cowork-files";

const DOOR = "*/api/v1/orgs/acme/cowork";

const port = (movePage = vi.fn(async () => {})) =>
  createFilePort("acme", { movePage });

describe("the files of an organization", () => {
  it("says what file a page holds, and none of a page without one", async () => {
    answerCowork([
      coworkPage({
        id: "p-file",
        title: "Sheet",
        kind: "file",
        version: 3,
        file: { mediaType: "application/pdf", bytes: 7 },
      }),
      coworkPage({ id: "p-plan", title: "Plan" }),
    ]);

    expect(await port().about("p-file")).toEqual({
      page: "p-file",
      name: "Sheet",
      type: "application/pdf",
      size: 7,
      version: 3,
    });
    expect(await port().about("p-plan")).toBeNull();
  });

  it("starts an upload into a drawer and keeps the refusal's numbers", async () => {
    let asked: unknown;
    server.use(
      http.post(`${DOOR}/uploads`, async ({ request }) => {
        asked = await request.json();
        return HttpResponse.json(
          {
            detail: "no room",
            reason: "storage_full",
            left: 5,
            returning: 2,
            returnsAt: "2026-12-24T00:00:00Z",
          },
          { status: 409 },
        );
      }),
    );

    const started = port().startUpload({
      name: "a.bin",
      size: 9,
      target: { parent: "p-drawer" },
    });

    await expect(started).rejects.toMatchObject({
      status: 409,
      code: "storage_full",
      left: 5,
      returning: 2,
      returnsAt: Date.parse("2026-12-24T00:00:00Z"),
    });
    expect(asked).toEqual({ name: "a.bin", size: 9, parent: "p-drawer" });
  });

  it("reads the room left, less what is held and on its way back", async () => {
    server.use(
      http.get(`${DOOR}/usage`, () =>
        HttpResponse.json({
          bytes: 0,
          limit: 0,
          files: {
            available: true,
            used: 10,
            reserved: 5,
            returning: 3,
            limit: 100,
            fileLimit: 50,
          },
        }),
      ),
    );

    expect(await port().room()).toEqual({
      usable: true,
      fileLimit: 50,
      left: 82,
      returning: 3,
    });
  });

  it("puts a page moved after nothing first", async () => {
    const movePage = vi.fn(async () => {});

    await port(movePage).movePage("p-a", "p-drawer", "");

    expect(movePage).toHaveBeenCalledWith("p-a", "p-drawer", undefined);
  });

  it("reads and saves a page's file at garam's own address", async () => {
    answerCowork([
      coworkPage({
        id: "p-file",
        title: "Sheet",
        kind: "file",
        file: { mediaType: "application/pdf", bytes: 7 },
      }),
    ]);
    const clicked: string[] = [];
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(function (this: HTMLAnchorElement) {
        clicked.push(this.getAttribute("href") ?? "");
      });

    await port().download("p-file");

    const address = "/api/v1/orgs/acme/cowork/nodes/p-file/file";
    expect(await port().readAddress("p-file")).toBe(address);
    expect(clicked).toEqual([address]);
    click.mockRestore();
  });

  it("sends a part's bytes", async () => {
    let got = "";
    server.use(
      http.put(`${DOOR}/uploads/u-1/parts/2`, async ({ request }) => {
        got = await request.text();
        return new HttpResponse(null, { status: 204 });
      }),
    );

    await port().putPart(
      "u-1",
      2,
      // The one Node sends; jsdom's own is not read by its fetch.
      new NodeBlob(["abc"]) as unknown as Blob,
      new AbortController().signal,
    );

    expect(got).toBe("abc");
  });

  it("answers the file a finished upload made", async () => {
    server.use(
      http.post(`${DOOR}/uploads/u-1/finish`, () =>
        HttpResponse.json(
          coworkPage({
            id: "p-new",
            title: "a.bin",
            kind: "file",
            file: { mediaType: "application/octet-stream", bytes: 9 },
          }),
        ),
      ),
    );

    expect(await port().finishUpload("u-1")).toMatchObject({
      page: "p-new",
      name: "a.bin",
      size: 9,
    });
  });
});
