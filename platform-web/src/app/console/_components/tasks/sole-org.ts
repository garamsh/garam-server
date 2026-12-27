"use client";

import { createContext } from "react";

/**
 * Whether the person belongs to one organization alone. A row then
 * leaves the organization's name out: every row would carry the same.
 */
export const SoleOrg = createContext(false);
