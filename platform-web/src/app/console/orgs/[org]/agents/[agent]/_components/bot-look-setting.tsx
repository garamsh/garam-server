"use client";

import { useState, useTransition } from "react";

import { BotAvatar } from "@garam/design/components/bot-avatar";
import {
  BotLookPicker,
  type BotLookPickerWords,
} from "@garam/design/components/bot-look-picker";
import {
  defaultBotLook,
  lookOfAnswer,
  type AnsweredLook,
} from "@garam/design/lib/bot-look";
import { Button } from "@garam/design/ui/button";
import { setBotLook } from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import { orRefusal } from "@/lib/unsent-action";

/** The picker's words, from the console's catalogue. */
function useLookWords(): BotLookPickerWords {
  const t = useTranslator();
  return {
    preview: t("orgBots.lookPickerPreview"),
    character: t("orgBots.lookPickerCharacter"),
    color: t("orgBots.lookPickerColor"),
    headwear: t("orgBots.lookPickerHeadwear"),
    face: t("orgBots.lookPickerFace"),
    tool: t("orgBots.lookPickerTool"),
    noHeadwear: t("orgBots.lookPickerNoHeadwear"),
    noFace: t("orgBots.lookPickerNoFace"),
    noTool: t("orgBots.lookPickerNoTool"),
    characters: {
      Loa: t("orgBots.lookCharacterLoa"),
      Reviewer: t("orgBots.lookCharacterReviewer"),
      Researcher: t("orgBots.lookCharacterResearcher"),
      Ops: t("orgBots.lookCharacterOps"),
      Writer: t("orgBots.lookCharacterWriter"),
      Guide: t("orgBots.lookCharacterGuide"),
    },
    colors: {
      indigo: t("orgBots.lookColorIndigo"),
      amber: t("orgBots.lookColorAmber"),
      teal: t("orgBots.lookColorTeal"),
      orange: t("orgBots.lookColorOrange"),
      rose: t("orgBots.lookColorRose"),
      lime: t("orgBots.lookColorLime"),
    },
    heads: {
      headset: t("orgBots.lookHeadHeadset"),
      hardhat: t("orgBots.lookHeadHardhat"),
      cap: t("orgBots.lookHeadCap"),
      beanie: t("orgBots.lookHeadBeanie"),
      antenna: t("orgBots.lookHeadAntenna"),
    },
    faces: {
      glasses: t("orgBots.lookFaceGlasses"),
    },
    tools: {
      clipboard: t("orgBots.lookToolClipboard"),
      magnifier: t("orgBots.lookToolMagnifier"),
      wrench: t("orgBots.lookToolWrench"),
      pencil: t("orgBots.lookToolPencil"),
    },
  };
}

/**
 * How a declared bot looks, changed with the app's picker: opened, tried
 * on, then kept. A refused save keeps what was chosen.
 */
export function BotLookSetting({
  org,
  bot,
  grn,
  look,
}: {
  org: string;
  bot: string;
  grn: string;
  look?: AnsweredLook;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const words = useLookWords();
  const kept = look ? lookOfAnswer(look, grn) : defaultBotLook(grn);
  // The look being tried on, absent while the picker is closed.
  const [draft, setDraft] = useState<typeof kept>();
  const [failure, setFailure] = useState<string>();
  const [pending, start] = useTransition();
  const save = () =>
    start(async () => {
      setFailure(undefined);
      const saved = await orRefusal(setBotLook(org, bot, draft!));
      if (saved.status === "saved") setDraft(undefined);
      else setFailure(saved.message);
    });
  return (
    <section aria-label={t("orgBots.look")} className="flex flex-col gap-3">
      <div className="flex items-center gap-3">
        <BotAvatar botId={grn} look={kept} size={56} />
        {!draft && (
          <Button
            variant="outline"
            disabled={!hydrated}
            onClick={() => setDraft(kept)}
          >
            {t("orgBots.lookChange")}
          </Button>
        )}
      </div>
      {draft && (
        <>
          <BotLookPicker value={draft} onChange={setDraft} words={words} />
          {failure && (
            <p role="alert" className="text-destructive">
              {failure}
            </p>
          )}
          <div className="flex flex-wrap gap-2">
            <Button onClick={save} disabled={pending}>
              {pending ? t("orgBots.editSaving") : t("orgBots.lookSave")}
            </Button>
            <Button
              variant="outline"
              disabled={pending}
              onClick={() => {
                setDraft(undefined);
                setFailure(undefined);
              }}
            >
              {t("orgBots.lookCancel")}
            </Button>
          </div>
        </>
      )}
    </section>
  );
}
