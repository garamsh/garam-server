import "server-only";

import { cookies } from "next/headers";

import { MENU_WIDTH_COOKIE, menuWidth } from "@garam/design/menu/width.ts";

/** The menu column's width for the request being served. */
export async function readMenuWidth(): Promise<number> {
  return menuWidth((await cookies()).get(MENU_WIDTH_COOKIE)?.value);
}
