import { env } from "@/env";
import { assetLinks } from "@/features/app-links";

// Read when asked for, so one image serves every deployment.
export const dynamic = "force-dynamic";

export function GET() {
  return assetLinks(env.GARAM_ANDROID_CERT_SHA256);
}
