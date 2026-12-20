import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath, refusableRead, type RefusableRead } from "./orgs";

/**
 * Trusted signers of workspace plugins and images: the spec of the cluster's
 * TrustPolicy (cluster-connection DECL-17). It holds no secret.
 */
export type TrustPolicySpec = components["schemas"]["TrustPolicySpec"];
/** The organization's trusted signers and what its clusters report. */
export type TrustPolicyView = components["schemas"]["TrustPolicyView"];
/** One instance's access to its cluster's policy, and the policy read. */
export type InstanceTrustPolicy = components["schemas"]["InstanceTrustPolicy"];

export const TrustPolicySpecParser = parserFor<TrustPolicySpec>()(
  z.object({
    requireSignature: z.boolean(),
    cosign: z
      .object({
        publicKeys: z.array(z.string()).optional(),
        identities: z
          .array(
            z.object({
              issuer: z.string().optional(),
              issuerRegExp: z.string().optional(),
              subject: z.string().optional(),
              subjectRegExp: z.string().optional(),
            }),
          )
          .optional(),
        trustedRoot: z.string().optional(),
      })
      .optional(),
    notation: z
      .object({
        certificates: z.array(z.string()).optional(),
        identities: z.array(z.string()).optional(),
      })
      .optional(),
  }),
);

export const TrustPolicyViewParser = parserFor<TrustPolicyView>()(
  z.object({
    trustPolicy: TrustPolicySpecParser.nullable(),
    editable: z.boolean(),
    instances: z.array(
      z.object({
        instance: z.string(),
        name: z.string(),
        access: z.enum(["none", "read", "write"]),
        trustPolicy: TrustPolicySpecParser.optional(),
      }),
    ),
  }),
);

/**
 * The organization's trusted signers (garam-server#45), with each of
 * its instances' access to its cluster's policy. A deployment keeping
 * none answers unavailable, which reads as unreachable here.
 */
export async function readTrustPolicy(
  org: string,
): Promise<RefusableRead<TrustPolicyView>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/trust-policy`,
      TrustPolicyViewParser,
    ),
  );
}
