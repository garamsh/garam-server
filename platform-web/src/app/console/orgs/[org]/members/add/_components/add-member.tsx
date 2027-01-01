"use client";

import Link from "next/link";
import { useEffect, useState } from "react";

import { FormRow, FormSheet } from "@garam/design/roles/form.tsx";
import { Button } from "@garam/design/ui/button";
import { useTranslator } from "@/lib/messages/locale-context";

import { setCrumbLeaf } from "../../../../../_components/frame/crumbs";
import { orgHref } from "../../../../../_components/navigation";
import { BotForm, type BotSetup } from "./bot-form";
import { PersonForm, type PersonSetup, type Sent } from "./person-form";

export type MemberKind = "person" | "bot";

/**
 * The one form a member is added with: a person by invitation, or a bot
 * by its role. A kind the caller may not add is not offered.
 */
export function AddMember({
  org,
  kind,
  person,
  bot,
}: {
  org: string;
  kind: MemberKind;
  /** Absent where the caller may not invite. */
  person?: PersonSetup;
  /** Absent where the caller may not create a bot here. */
  bot?: BotSetup;
}) {
  const t = useTranslator();
  const [chosen, setChosen] = useState(kind);
  const [sent, setSent] = useState<Sent>();
  const shown = (chosen === "bot" && bot) || !person ? "bot" : "person";
  useEffect(() => {
    setCrumbLeaf(orgHref(org, "members/add"), t("addMember.title"));
  }, [org, t]);

  const kinds = (
    <FormSheet>
      <FormRow label={t("addMember.kind")}>
        <div role="radiogroup" aria-label={t("addMember.kind")} data-kinds="">
          {(["person", "bot"] as const)
            .filter((one) => (one === "person" ? person : bot))
            .map((one) => (
              <button
                key={one}
                type="button"
                role="radio"
                aria-checked={shown === one}
                onClick={() => setChosen(one)}
              >
                {t(`addMember.${one}`)}
              </button>
            ))}
        </div>
      </FormRow>
    </FormSheet>
  );
  const cancel = (
    <Button asChild variant="outline">
      <Link href={orgHref(org, "members")}>{t("addMember.cancel")}</Link>
    </Button>
  );
  return shown === "bot" && bot ? (
    <BotForm org={org} setup={bot} kinds={kinds} cancel={cancel} />
  ) : (
    person && (
      <PersonForm
        org={org}
        setup={person}
        kinds={kinds}
        cancel={cancel}
        sent={sent}
        onSent={setSent}
      />
    )
  );
}
