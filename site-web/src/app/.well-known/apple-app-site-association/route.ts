import { env } from "@/env";
import { appleAssociation } from "@/features/app-links";

// Read when asked for, so one image serves every deployment.
export const dynamic = "force-dynamic";

export function GET() {
  return appleAssociation(env.GARAM_APPLE_TEAM_ID);
}
