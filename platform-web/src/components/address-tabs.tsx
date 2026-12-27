"use client";

import { createContext, useContext, type ComponentProps } from "react";

import { usePathname, useSearchParams } from "next/navigation";

import { Tabs, TabsTrigger } from "@garam/design/ui/tabs";

import { useAddressChoice } from "@/hooks/use-address";

type Shown = {
  href: (value: string) => string;
  choose: (value: string) => void;
};

const AddressTabsContext = createContext<Shown | null>(null);

/**
 * Tabs whose open one is in the address (`?tab=`): each trigger is a
 * link to it, and back and reload come to the same tab. Every panel is
 * drawn from what the page already read.
 */
export function AddressTabs({
  values,
  name = "tab",
  ...props
}: Omit<
  ComponentProps<typeof Tabs>,
  "value" | "defaultValue" | "onValueChange"
> & {
  /** The tabs there are, the first being the one shown unasked. */
  values: readonly string[];
  name?: string;
}) {
  const [shown, choose] = useAddressChoice(name, values, values[0] ?? "");
  const path = usePathname();
  const query = useSearchParams();
  const href = (value: string) => {
    const next = new URLSearchParams(query?.toString());
    if (value === values[0]) next.delete(name);
    else next.set(name, value);
    return next.size ? `${path}?${next}` : (path ?? "");
  };
  return (
    <AddressTabsContext value={{ href, choose }}>
      <Tabs value={shown} onValueChange={(next) => choose(next)} {...props} />
    </AddressTabsContext>
  );
}

/** One tab of `AddressTabs`, drawn as the design's trigger is. */
export function AddressTab({
  value,
  children,
  ...props
}: ComponentProps<typeof TabsTrigger>) {
  const tabs = useContext(AddressTabsContext);
  if (!tabs) throw new Error("AddressTab stands inside AddressTabs");
  return (
    <TabsTrigger value={value} asChild {...props}>
      <a
        href={tabs.href(value)}
        // A press that asks for another window is the browser's, and
        // moves no tab here.
        onMouseDown={(event) => {
          if (event.metaKey || event.shiftKey || event.ctrlKey) {
            event.preventDefault();
          }
        }}
        onClick={(event) => {
          if (event.metaKey || event.shiftKey || event.ctrlKey) return;
          event.preventDefault();
          tabs.choose(value);
        }}
      >
        {children}
      </a>
    </TabsTrigger>
  );
}
