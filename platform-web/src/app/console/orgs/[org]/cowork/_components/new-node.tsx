"use client";

import { Plus } from "lucide-react";

import type { CoworkNodeType } from "@/features/orgs";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import { Button } from "@garam/design/ui/button";

import { NewNodeDialog } from "../../../../_components/cowork/dialogs";

/**
 * A drawer's own `+`: "+ New" over its children, or "+ Create the first
 * item" in an empty one (mockup 14 screen 05), both opening the type
 * picker with the drawer's default first.
 */
export function NewNode({
  org,
  parent,
  parentName,
  defaultType,
  first = false,
}: {
  org: string;
  parent: string;
  parentName: string;
  defaultType?: CoworkNodeType;
  first?: boolean;
}) {
  const hydrated = useHydrated();
  const t = useTranslator();
  return (
    <NewNodeDialog
      trigger={
        <Button variant={first ? "default" : "outline"} disabled={!hydrated}>
          <Plus aria-hidden />
          {t(first ? "cowork.first" : "cowork.new")}
        </Button>
      }
      org={org}
      parent={parent}
      parentName={parentName}
      defaultType={defaultType}
    />
  );
}
