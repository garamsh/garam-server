import { z } from "zod";

import { garamFetch } from "@/lib/garam";

/**
 * The ways this deployment can add, or none where garam did not answer:
 * one it cannot confirm is not offered.
 */
export async function listProviders(): Promise<string[]> {
  try {
    return await garamFetch("/auth/providers", z.array(z.string()));
  } catch {
    return [];
  }
}
