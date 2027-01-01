import { CopyField } from "@/components/copy-field";
import { AddressTab, AddressTabs } from "@/components/address-tabs";
import { cn } from "@garam/design/lib/class-names";
import { TabsContent, TabsList } from "@garam/design/ui/tabs";

import { DangerZone, type DangerAction } from "./danger-zone";

/** One tab of a detail page. */
export type DetailTab = {
  value: string;
  label: string;
  content: React.ReactNode;
};

/** One fact the header states beside the name: "Epoch", "7". */
export type HeaderFact = { term: string; description: React.ReactNode };

/**
 * A page for one object: its header — its mark, name, copyable id in
 * mono, status, the facts that say where it stands, and actions — then
 * a summary that stays above every tab, then its tabs, with the danger zone closing the last tab. The id is never
 * the title: the name is, and the id is what a visitor copies. An
 * inactive tab is hidden rather than unmounted.
 */
export function DetailPage({
  mark,
  name,
  idLabel,
  id,
  status,
  statusUnder = false,
  facts,
  actions,
  summary,
  tabs,
  dangerZone,
  aside,
}: {
  /** A member's shape (ADR-0113), drawn before the name. */
  mark?: React.ReactNode;
  name: string;
  /** What the identifier is called, as its copy control names it. */
  idLabel?: string;
  /** Left out where the page shows it in `aside` instead. */
  id?: string;
  /** A `StatusDot` saying where the object stands. */
  status?: React.ReactNode;
  /** Puts the status under the name, with the mark beside both. */
  statusUnder?: boolean;
  /** What the header states of the object, in a row under its id. */
  facts?: readonly HeaderFact[];
  /** The object's actions menu. */
  actions?: React.ReactNode;
  /** What is said of the object before any tab is chosen. */
  summary?: React.ReactNode;
  tabs: readonly DetailTab[];
  dangerZone?: readonly DangerAction[];
  /** Details beside the summary and tabs, under them on a narrow screen. */
  aside?: React.ReactNode;
}) {
  const last = tabs.at(-1)?.value;
  const main = (
    <>
      {summary}
      {tabs.length > 0 && (
        <AddressTabs values={tabs.map((tab) => tab.value)} className="gap-6">
          {/* Scrolls sideways where the tabs outrun a narrow screen, rather
            than widening the page; the padding keeps the active tab's
            underline inside the scroll box. */}
          <div className="overflow-x-auto border-b pb-0.5 [scrollbar-width:none]">
            <TabsList variant="line" className="w-max min-w-full justify-start">
              {tabs.map((tab) => (
                <AddressTab
                  key={tab.value}
                  value={tab.value}
                  className="flex-none px-2"
                >
                  {tab.label}
                </AddressTab>
              ))}
            </TabsList>
          </div>
          {/* `forceMount` keeps what a person typed in a panel, a refusal
            and an inline outcome included, across a switch; it also
            leaves an inactive panel unhidden, so its state hides it. */}
          {tabs.map((tab) => (
            <TabsContent
              key={tab.value}
              value={tab.value}
              forceMount
              className="flex flex-col gap-6 data-[state=inactive]:hidden"
            >
              {tab.content}
              {tab.value === last && dangerZone && dangerZone.length > 0 && (
                <DangerZone actions={dangerZone} />
              )}
            </TabsContent>
          ))}
        </AddressTabs>
      )}
    </>
  );
  return (
    <div className="flex flex-col gap-6">
      <div
        className={cn(
          "flex flex-wrap justify-between gap-x-4 gap-y-3",
          statusUnder ? "items-center" : "items-start",
        )}
      >
        <div className="flex min-w-0 flex-col gap-1.5">
          {statusUnder ? (
            <div className="flex min-w-0 items-center gap-4">
              {mark}
              <div className="flex min-w-0 flex-col items-stretch! gap-0.5">
                <h1 className="truncate screen-title">{name}</h1>
                {status}
              </div>
            </div>
          ) : (
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
              {mark}
              <h1 className="truncate screen-title">{name}</h1>
              {status}
            </div>
          )}
          {id !== undefined && idLabel !== undefined && (
            <CopyField label={idLabel} value={id} hideLabel />
          )}
          {facts && facts.length > 0 && (
            <dl className="flex flex-wrap gap-x-6 gap-y-1.5 pt-1">
              {facts.map((fact) => (
                <div key={fact.term} className="flex flex-col">
                  <dt className="text-xs text-muted-foreground">{fact.term}</dt>
                  <dd>{fact.description}</dd>
                </div>
              ))}
            </dl>
          )}
        </div>
        {actions && (
          <div className="flex max-w-full flex-wrap items-center gap-2">
            {actions}
          </div>
        )}
      </div>
      {aside ? (
        <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_18rem]">
          <div className="flex min-w-0 flex-col gap-6">{main}</div>
          {aside}
        </div>
      ) : (
        main
      )}
    </div>
  );
}
