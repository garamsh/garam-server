import { z } from "zod";

/** The packages a release carries: what each file installs. */
export const PACKAGE_KINDS = ["deb", "rpm", "arch"] as const;

const fileName = z
  .string()
  .regex(/^[A-Za-z0-9][A-Za-z0-9._+~-]*$/u, "a bare file name");

const releaseFile = z.object({
  name: fileName,
  product: z.enum(["garam", "mvmd"]),
  kind: z.enum(PACKAGE_KINDS),
  size: z.number().int().nonnegative(),
  sha256: z.string().regex(/^[0-9a-f]{64}$/u),
  /** The detached signature's name, absent while the file is unsigned. */
  signature: fileName.nullable().default(null),
});

const release = z.object({
  version: z.string().regex(/^\d+\.\d+\.\d+(-(dev|rc)\.[1-9]\d*)?$/u),
  prerelease: z.boolean(),
  date: z.iso.datetime(),
  files: z.array(releaseFile),
});

/** What CI writes to `index.json` in the release storage, newest first. */
export const releaseIndex = z.object({ releases: z.array(release) });

export type ReleaseFile = z.infer<typeof releaseFile>;
export type Release = z.infer<typeof release>;
