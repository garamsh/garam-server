"use client";

import { useEffect } from "react";

import { setCrumbLeaf } from "../../../../../../_components/frame/crumbs";

/** Ends the console's crumbs with the domain's name on its page. */
export function DomainCrumb({ href, name }: { href: string; name: string }) {
  useEffect(() => setCrumbLeaf(href, name), [href, name]);
  return null;
}
