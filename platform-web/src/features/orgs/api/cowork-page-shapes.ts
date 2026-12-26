import { z } from "zod";

import { parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { CommentsStateShape } from "./cowork-sharing";

type Schemas = components["schemas"];

const Option = z.object({
  id: z.string(),
  name: z.string(),
  color: z.enum([
    "gray",
    "brown",
    "orange",
    "yellow",
    "green",
    "blue",
    "purple",
    "pink",
    "red",
  ]),
});
const Definition = z.object({
  id: z.string().optional(),
  name: z.string(),
  kind: z.enum([
    "status",
    "person",
    "people",
    "date",
    "select",
    "text",
    "number",
    "checkbox",
    "relation",
  ]),
  options: z.array(Option).optional(),
  day: z.boolean().optional(),
});
const View = z.object({
  id: z.string(),
  name: z.string(),
  layout: z.enum(["table", "board", "calendar", "list"]),
  // The server writes a view that was never given either as null.
  filter: z
    .array(z.custom<Schemas["CoworkCondition"]>())
    .nullable()
    .transform((conditions) => conditions ?? []),
  sort: z
    .array(z.custom<Schemas["CoworkSortKey"]>())
    .nullable()
    .transform((keys) => keys ?? []),
  groupBy: z.string().optional(),
  dateBy: z.string().optional(),
  hidden: z.array(z.string()).optional(),
});
export const PageShape = z.object({
  id: z.string(),
  parent: z.string().optional(),
  position: z.string(),
  kind: z.enum(["page", "canvas", "file", "chat_room"]),
  title: z.string(),
  // Any word is read: a server reserves pages this console may not
  // know, and the type names only the words of the pinned API.
  reserved: z
    .custom<NonNullable<Schemas["CoworkPage"]["reserved"]>>(
      (word) => typeof word === "string",
    )
    .optional(),
  body: z.string().optional(),
  properties: z.record(z.string(), z.unknown()),
  sheet: z.object({
    properties: z.array(Definition),
    ownProperties: z.array(Definition).optional(),
    views: z.array(View),
    template: z.string().optional(),
    folder: z.boolean().optional(),
    asTemplate: z.boolean().optional(),
  }),
  access: z.object({
    role: z.enum(["view", "comment", "edit", "manage"]),
    own: z.boolean(),
  }),
  trashedAt: z.string().optional(),
  file: z
    .object({
      name: z.string().optional(),
      mediaType: z.string(),
      bytes: z.number(),
    })
    .optional(),
  runs: z.array(z.custom<Schemas["CoworkRun"]>()).optional(),
  commentsState: CommentsStateShape.optional(),
  shared: z.boolean().optional(),
  author: z.string(),
  editor: z.string(),
  version: z.number(),
  size: z.number(),
  createdAt: z.string(),
  changedAt: z.string(),
  parentTitle: z.string().optional(),
});
export const PageParser = parserFor<Schemas["CoworkPage"]>()(PageShape);
export const PageListParser = parserFor<Schemas["CoworkPageList"]>()(
  z.object({
    pages: z.array(PageShape),
    nextPageToken: z.string().optional(),
    folders: z.boolean().optional(),
    partial: z.boolean().optional(),
  }),
);

/** The pages a "my" list answers with, each with how it names the caller. */
export const AgendaParser = parserFor<Schemas["CoworkAgenda"]>()(
  z.object({
    entries: z.array(
      z.object({
        page: PageShape,
        roles: z.array(z.enum(["assignee", "accountable", "attendee"])),
      }),
    ),
    nextPageToken: z.string().optional(),
  }),
);

export const RoomMessageListParser = parserFor<
  Schemas["CoworkRoomMessageList"]
>()(
  z.object({
    messages: z.array(
      z.object({
        id: z.string(),
        sender: z.string(),
        body: z.string(),
        sentAt: z.string(),
      }),
    ),
    nextPageToken: z.string().optional(),
  }),
);
