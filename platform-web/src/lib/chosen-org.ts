/**
 * The cookie naming the organization last opened, which the menu's
 * organization-less addresses show (ADR-0399). It is a preference and
 * no claim: every read of it checks the caller's organizations.
 */
export const CHOSEN_ORG_COOKIE = "garam_org";
