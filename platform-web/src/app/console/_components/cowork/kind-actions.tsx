"use client";

import { useRouter } from "next/navigation";

import { useTranslator } from "@/lib/messages/locale-context";

import { usePageAction } from "../page-actions";
import { coworkHref } from "./links";
import { usePort } from "./ports";
import { notify } from "./toasts";

/**
 * Lists a new canvas and a new chat room in the command palette while
 * the Cowork route is on screen.
 */
export function KindActions({
  org,
  user,
  after,
  timeZone,
}: {
  org: string;
  user: string;
  after?: string;
  timeZone: string;
}) {
  const t = useTranslator();
  const router = useRouter();
  const port = usePort(user, org, timeZone);
  const make = async (kind: "canvas" | "chat_room") => {
    try {
      const made = await port.createOfKind(kind, after);
      router.push(coworkHref(org, made.id));
    } catch (error) {
      notify(error instanceof Error ? error.message : String(error));
    }
  };
  usePageAction(
    {
      label: t("cowork.newCanvas"),
      consequence: t("cowork.newCanvasSaid"),
    },
    () => void make("canvas"),
  );
  usePageAction(
    { label: t("cowork.newRoom"), consequence: t("cowork.newRoomSaid") },
    () => void make("chat_room"),
  );
  return null;
}
