"use client";

import { usePathname } from "next/navigation";

import { namedAddress } from "@/lib/locale";

import { DownloadButton } from "./download-button";

/**
 * The header's download button, on every public page but the download
 * page itself, and left out on a phone, where the page's own button is
 * the whole width.
 */
export function HeaderDownload({
  href,
  label,
}: {
  href: string;
  label: string;
}) {
  const pathname = usePathname() ?? "/";
  if ((namedAddress(pathname)?.page ?? pathname) === "/download") return null;
  return (
    <DownloadButton
      href={href}
      label={label}
      className="h-11 rounded-[10px] px-[18px] text-[15.5px] max-[1000px]:hidden"
    />
  );
}
