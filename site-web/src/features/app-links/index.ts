/**
 * The two files with which a phone checks that garam's app and this
 * site are one owner's, so that the app offers the passwords saved for
 * the site (ADR-0452). Who signs the app is the deployment's to say:
 * without it, the file is not there.
 */

/** The app's bundle id on iOS and package name on Android. */
const APP_ID = "sh.garam.mobile";

export function appleAssociation(teamId: string | undefined): Response {
  if (!teamId) return absent();
  return Response.json({
    webcredentials: { apps: [`${teamId}.${APP_ID}`] },
  });
}

/** `fingerprints` is a comma-separated list: an app may be signed by
 * more than one certificate. */
export function assetLinks(fingerprints: string | undefined): Response {
  if (!fingerprints) return absent();
  return Response.json([
    {
      relation: ["delegate_permission/common.get_login_creds"],
      target: {
        namespace: "android_app",
        package_name: APP_ID,
        sha256_cert_fingerprints: fingerprints
          .split(",")
          .map((each) => each.trim().toUpperCase()),
      },
    },
  ]);
}

function absent(): Response {
  return new Response(null, { status: 404 });
}
