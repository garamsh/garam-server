"use client";

import type { TemplateCard } from "@garam/design/cowork/page/templates.tsx";
import { useEffect, useState } from "react";

import type { WebCoworkPort } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { notifyFailure } from "./toasts";

// A card is drawn from what its template writes, so each is read; past
// these a card stands without a picture of its lines.
const DRAWN = 24;

const NONE: TemplateCard[] = [];

/**
 * The organization's templates as cards, none while they are not wanted.
 * A list that cannot be read is said, and so is a card's part that
 * cannot be.
 */
export function useSavedTemplates(
  port: WebCoworkPort,
  wanted: boolean,
): TemplateCard[] {
  const t = useTranslator();
  const [cards, setCards] = useState(NONE);
  useEffect(() => {
    if (!wanted) return;
    let current = true;
    // Who uses it is who it is shared with (ADR-0436 decision 3). No
    // grant of its own on a shared page is the whole organization.
    const who = async (id: string) => {
      if (!port.wire(id)?.shared) return t("cowork.templateMine");
      const grants = await port.listShares(id).catch(() => undefined);
      if (!grants) return t("cowork.templateWhoUnread");
      return t(
        grants.length ? "cowork.templateShared" : "cowork.templateEveryone",
      );
    };
    const card = async (
      listed: Awaited<ReturnType<WebCoworkPort["templates"]>>[number],
      at: number,
    ): Promise<TemplateCard> => {
      let lines: TemplateCard["lines"];
      let unread = false;
      if (at < DRAWN) {
        try {
          lines = (await port.getPage(listed.id)).blocks.map((b) => b.type);
        } catch {
          unread = true;
        }
      }
      return {
        id: listed.id,
        name: listed.title || t("cowork.w.untitled"),
        about: unread ? t("cowork.templateUnread") : await who(listed.id),
        lines,
      };
    };
    port
      .templates()
      .then((list) => Promise.all(list.map(card)))
      .then(
        (read) => current && setCards(read),
        (error: unknown) => {
          if (!current) return;
          notifyFailure(
            t("cowork.templatesUnread", {
              why: error instanceof Error ? error.message : String(error),
            }),
          );
        },
      );
    return () => {
      current = false;
      setCards(NONE);
    };
  }, [port, wanted, t]);
  return cards;
}
