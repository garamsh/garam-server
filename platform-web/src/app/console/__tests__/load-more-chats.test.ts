import { HttpResponse, http } from "msw";
import { describe, expect, it } from "vitest";

import { moreChats } from "@/app/console/_components/load-more-chats";
import { API_URL, aliceMembership } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

const ENG = "grn:acme/iam/group/eng";
const OLD = "grn:root/iam/user/old";

const message = (body: string) => ({
  id: "m1",
  kind: "chat",
  sender: OLD,
  recipient: aliceMembership.userGrn,
  toGroup: false,
  body,
  sentAt: "2026-12-13T09:00:00Z",
});

/** The organization's chat answering the page a token names. */
function answer(chat: () => Response | Promise<Response>, seen: string[] = []) {
  server.use(
    http.get(`${API_URL}/v1/orgs/acme/chat`, ({ request }) => {
      seen.push(new URL(request.url).search);
      return chat();
    }),
    http.get(`${API_URL}/v1/orgs/acme/members`, () =>
      HttpResponse.json([aliceMembership]),
    ),
    http.get(`${API_URL}/v1/orgs/acme/groups`, () =>
      HttpResponse.json({
        groups: [
          {
            grn: ENG,
            orgGrn: "grn:root/iam/org/acme",
            name: "Engineers",
            roles: [],
            grants: [],
          },
        ],
      }),
    ),
    http.get(`${API_URL}/v1/orgs/acme/registered-bots`, () =>
      HttpResponse.json({ bots: [] }),
    ),
    http.get(`${API_URL}/v1/orgs/acme/bots`, () =>
      HttpResponse.json({ bots: [] }),
    ),
  );
}

describe("moreChats", () => {
  it("reads the page after the cursor, with names, unread and last words", async () => {
    const seen: string[] = [];
    answer(
      () =>
        HttpResponse.json({
          conversations: [
            {
              with: ENG,
              group: true,
              unread: 1,
              last: message("x".repeat(200)),
            },
            { with: OLD, group: false, unread: 0 },
          ],
          nextPageToken: "cursor-3",
          unread: 4,
        }),
      seen,
    );

    const page = await moreChats("acme", "cursor-2");

    expect(seen, "the cursor goes to the server as `pageToken`").toEqual([
      "?pageToken=cursor-2",
    ]);
    expect(page?.next).toBe("cursor-3");
    expect(page?.unread).toBe(4);
    expect(page?.rows[0]).toMatchObject({
      with: ENG,
      group: true,
      name: "Engineers",
      unread: 1,
    });
    expect(page?.rows[0]?.last).toHaveLength(80);
    expect(page?.rows[1]).toMatchObject({ name: "old", last: null });
  });

  it("names a bot declared on a cluster and counts it as a bot to chat with", async () => {
    const researcher = "grn:acme/iam/bot/decl-0123456789abcdef";
    answer(() =>
      HttpResponse.json({
        conversations: [{ with: researcher, group: false, unread: 0 }],
        unread: 0,
      }),
    );
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/chat/bots`, () =>
        HttpResponse.json({
          bots: [
            {
              grn: researcher,
              name: "Researcher",
              namespace: "research",
              instance: "grn:acme/iam/instance/5f60710a1b2c3d4e",
              instanceName: "Lab cluster",
            },
          ],
        }),
      ),
    );

    const page = await moreChats("acme", "cursor-2");

    expect(page?.rows[0]).toMatchObject({ name: "Researcher" });
    // The records and the registered bots are none: the cluster's bot
    // alone keeps New chat in the column.
    expect(page?.bots).toBe(true);
  });

  it("claims no bot where every list of bots answered empty", async () => {
    answer(() => HttpResponse.json({ conversations: [], unread: 0 }));

    expect((await moreChats("acme", "cursor-2"))?.bots).toBe(false);
  });

  it("is the end of the list where the page has no next page token", async () => {
    answer(() => HttpResponse.json({ conversations: [], unread: 0 }));

    expect(await moreChats("acme", "cursor-2")).toMatchObject({
      rows: [],
      next: null,
      unread: 0,
    });
  });

  it("gives null, not a thrown error, where the read is refused or unreachable", async () => {
    answer(() => problem(403, "permission_denied", "no"));
    expect(await moreChats("acme", "cursor-2")).toBeNull();

    answer(() => HttpResponse.error());
    expect(await moreChats("acme", "cursor-2")).toBeNull();
  });

  it("reads nothing for an organization or a cursor that is empty", async () => {
    const seen: string[] = [];
    answer(() => HttpResponse.json({ conversations: [], unread: 0 }), seen);

    expect(await moreChats("", "cursor-2")).toBeNull();
    expect(await moreChats("acme", "")).toBeNull();
    expect(seen, "control: a valid call does read").toEqual([]);
    await moreChats("acme", "cursor-2");
    expect(seen).toHaveLength(1);
  });
});
