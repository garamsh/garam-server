"use client";

import { useEffect } from "react";

import { setCrumbLeaf } from "./crumbs";

/** Ends the console's crumbs with the name of what the page at `href` is of. */
export function CrumbLeaf({ href, name }: { href: string; name: string }) {
  useEffect(() => setCrumbLeaf(href, name), [href, name]);
  return null;
}
