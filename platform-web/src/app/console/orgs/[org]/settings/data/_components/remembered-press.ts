import { resumeHref, type DataPress } from "@/lib/company-data-address";

// This tab's own store, which another site cannot write.
const KEY = "garam-company-data-press";

/** Remembers a press that may have to wait for a new sign-in. */
export function rememberPress(org: string, press: DataPress): void {
  try {
    window.sessionStorage.setItem(KEY, resumeHref(org, press));
  } catch {
    // Without the store the person presses again after signing in.
  }
}

/** Forgets the press, and answers whether it was the one remembered. */
export function takePress(org: string, press: DataPress): boolean {
  try {
    const held = window.sessionStorage.getItem(KEY);
    window.sessionStorage.removeItem(KEY);
    return held === resumeHref(org, press);
  } catch {
    return false;
  }
}
