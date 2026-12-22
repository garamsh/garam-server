import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { GrnParser, orgPath, refusableRead, type RefusableRead } from "./orgs";

/** An app an organization may install, as the API returns one. */
export type App = components["schemas"]["App"];
/** One app installed in the organization, as the API returns one. */
export type Installation = components["schemas"]["Installation"];
/**
 * One running copy of an installation's app. Its kind is what the
 * organization says it runs on, a string garam stores and never reads
 * (ADR-0192 decision 1).
 */
export type Instance = components["schemas"]["Instance"];
/** The public record of one key an instance registered. */
export type InstanceKey = components["schemas"]["InstanceKey"];
/** A one-time registration token, answered once. */
export type InstanceRegistrationToken =
  components["schemas"]["InstanceRegistrationToken"];
/** Where an instance's connector reaches garam (garam#2996). */
export type InstanceConnection = components["schemas"]["InstanceConnection"];
/** An instance created, with the token it registers with. */
export type CreatedInstance = components["schemas"]["CreatedInstance"];

export const AppParser = parserFor<App>()(
  z.object({
    grn: GrnParser,
    slug: z.string(),
    name: z.string(),
    description: z.string(),
    visibility: z.enum(["private", "public"]),
    requestedActions: z.array(z.string()),
    requestsBotHosting: z.boolean(),
    instances: z.enum(["none", "one", "many"]),
    delivery: z.enum(["pull"]),
    review: z
      .object({
        number: z.number(),
        requestedActions: z.array(z.string()),
        requestsBotHosting: z.boolean(),
      })
      .optional(),
    rejectionReason: z.string().optional(),
  }),
);

export const InstallationParser = parserFor<Installation>()(
  z.object({
    grn: GrnParser,
    orgGrn: GrnParser,
    appGrn: GrnParser,
    incarnation: z.string(),
    projects: z.array(GrnParser),
    botHosting: z.boolean(),
    acceptedActions: z.array(z.string()),
    createdBy: GrnParser,
    createdAt: z.string(),
  }),
);

export const InstanceParser = parserFor<Instance>()(
  z.object({
    grn: GrnParser,
    installationGrn: GrnParser,
    name: z.string(),
    description: z.string(),
    kind: z.string(),
    orgGrn: GrnParser,
    createdBy: GrnParser,
    createdAt: z.string(),
  }),
);

const InstanceKeyParser = parserFor<InstanceKey>()(
  z.object({
    kid: z.string(),
    state: z.enum(["active", "retiring", "revoked"]),
    createdAt: z.string(),
    retiresAt: z.string().optional(),
    revokedAt: z.string().optional(),
  }),
);

const InstanceConnectionParser = parserFor<InstanceConnection>()(
  z.object({
    url: z.string(),
    machineOrigin: z.string(),
    rootCertificate: z.string(),
  }),
);

const InstanceRegistrationTokenParser = parserFor<InstanceRegistrationToken>()(
  z.object({
    registrationToken: z.string(),
    expiresAt: z.string(),
    connection: InstanceConnectionParser.optional(),
  }),
);

export const CreatedInstanceParser = parserFor<CreatedInstance>()(
  z.object({
    instance: InstanceParser,
    registration: InstanceRegistrationTokenParser,
  }),
);

export const ReissuedRegistrationParser = InstanceRegistrationTokenParser;

/** The installation's path below its organization. */
function installationPath(org: string, installation: string): string {
  return `/orgs/${orgPath(org)}/installations/${orgPath(installation)}`;
}

/**
 * The apps the organization may install: its own and every public one.
 * A refusal is returned rather than answered with not-found, for a
 * page that also reads the organization.
 */
export function lookupApps(org: string): Promise<RefusableRead<App[]>> {
  return refusableRead(
    garamFetchAuthenticated(`/orgs/${orgPath(org)}/apps`, z.array(AppParser)),
  );
}

/** One app the organization may install, by its slug. */
export function getApp(org: string, app: string): Promise<RefusableRead<App>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/apps/${orgPath(app)}`,
      AppParser,
    ),
  );
}

/** The apps the organization has installed, ordered by GRN. */
export function lookupInstallations(
  org: string,
): Promise<RefusableRead<Installation[]>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/installations`,
      z.array(InstallationParser),
    ),
  );
}

/** One installation, named by its app's slug. */
export function getInstallation(
  org: string,
  installation: string,
): Promise<RefusableRead<Installation>> {
  return refusableRead(
    garamFetchAuthenticated(
      installationPath(org, installation),
      InstallationParser,
    ),
  );
}

/** The instances of an installation, ordered by GRN. */
export function lookupInstances(
  org: string,
  installation: string,
): Promise<RefusableRead<Instance[]>> {
  return refusableRead(
    garamFetchAuthenticated(
      `${installationPath(org, installation)}/instances`,
      z.array(InstanceParser),
    ),
  );
}

/** One instance of an installation, by its identifier. */
export function getInstance(
  org: string,
  installation: string,
  instance: string,
): Promise<RefusableRead<Instance>> {
  return refusableRead(
    garamFetchAuthenticated(
      `${installationPath(org, installation)}/instances/${orgPath(instance)}`,
      InstanceParser,
    ),
  );
}

/**
 * The keys an instance registered, withdrawn ones included, oldest
 * first. A refusal is returned: the page reading it has read the
 * instance, so a refusal here is about the keys alone.
 */
export async function listInstanceKeys(
  org: string,
  installation: string,
  instance: string,
): Promise<RefusableRead<InstanceKey[]>> {
  const read = await refusableRead(
    garamFetchAuthenticated(
      `${installationPath(org, installation)}/instances/${orgPath(instance)}/keys`,
      z.object({ keys: z.array(InstanceKeyParser) }),
    ),
  );
  return read.status === "ok" ? { status: "ok", data: read.data.keys } : read;
}

/**
 * When the instance's latest authenticated request reached garam, null
 * where none has.
 */
export function lookupInstanceContact(
  org: string,
  installation: string,
  instance: string,
): Promise<RefusableRead<string | null>> {
  return refusableRead(
    garamFetchAuthenticated(
      reportPath(org, installation, instance),
      z.object({ lastContactAt: z.string().nullable() }),
    ).then((view) => view.lastContactAt),
  );
}

/**
 * Whether the instance's connector serves the garam tools to every bot,
 * false where its report does not say so or cannot be read: a bot then
 * declares them, which a connector that serves them answers once.
 */
export async function connectorServesHub(
  org: string,
  installation: string,
  instance: string,
): Promise<boolean> {
  const read = await refusableRead(
    garamFetchAuthenticated(
      reportPath(org, installation, instance),
      z.object({
        report: z
          .object({
            connector: z.object({ hub: z.boolean().optional() }).optional(),
          })
          .nullable(),
      }),
    ),
  );
  return read.status === "ok" && read.data.report?.connector?.hub === true;
}

function reportPath(
  org: string,
  installation: string,
  instance: string,
): string {
  return `${installationPath(org, installation)}/instances/${orgPath(instance)}/report`;
}

type ReportOutcome = components["schemas"]["DeclarationOutcome"];

/** What an instance made of one declaration, and what it said of it. */
export type DeclarationOutcome = Pick<
  ReportOutcome,
  "id" | "generation" | "outcome" | "message"
>;

/** What the instance page reads of garam's view of an instance's reports. */
export type InstanceReport = {
  lastContactAt: string | null;
  outcomes: DeclarationOutcome[];
  running: RunningCondition[];
  /** The connector program's version, absent where none was reported. */
  connectorVersion?: string;
};

/**
 * The `Running` condition of a garam-owned Bot as its cluster reported
 * it (garam-bot runtime.md §The status contract), of the object's
 * generation the report carries. Display data (REP-9).
 */
export type RunningCondition = {
  /** The declaration's identifier. */
  id: string;
  status: "True" | "False";
  reason: string;
  message?: string;
};

const DeclarationOutcomeParser = parserFor<DeclarationOutcome>()(
  z.object({
    id: z.string(),
    generation: z.number(),
    outcome: z.enum([
      "applied",
      "conflict",
      "invalid",
      "namespaceNotWatched",
      "refused",
    ]),
    message: z.string().optional(),
  }),
);

const ReportedBot = z.object({
  kind: z.literal("Bot"),
  owner: z.literal("garam"),
  declarationId: z.string(),
  generation: z.number(),
  status: z.object({
    conditions: z.array(z.record(z.string(), z.unknown())),
  }),
});

const Running = z.object({
  type: z.literal("Running"),
  status: z.enum(["True", "False"]),
  reason: z.string(),
  message: z.string().optional(),
  observedGeneration: z.number(),
});

/**
 * Each Bot's `Running` condition where it is of the object as reported.
 * A status is kept as its cluster wrote it, so one of another shape says
 * nothing rather than fail the read.
 */
function runningConditions(objects: unknown[]): RunningCondition[] {
  return objects.flatMap((object) => {
    const bot = ReportedBot.safeParse(object);
    if (!bot.success) return [];
    const { declarationId, generation, status } = bot.data;
    return status.conditions.flatMap((condition) => {
      const running = Running.safeParse(condition);
      if (!running.success || running.data.observedGeneration !== generation) {
        return [];
      }
      const { reason, message } = running.data;
      return [
        { id: declarationId, status: running.data.status, reason, message },
      ];
    });
  });
}

/** An instance's last contact and what its latest report made of each declaration. */
export function lookupInstanceReport(
  org: string,
  installation: string,
  instance: string,
): Promise<RefusableRead<InstanceReport>> {
  return refusableRead(
    garamFetchAuthenticated(
      reportPath(org, installation, instance),
      z.object({
        lastContactAt: z.string().nullable(),
        report: z
          .object({
            connector: z.object({ version: z.string() }).optional(),
            declarations: z.array(DeclarationOutcomeParser),
            objects: z.array(z.unknown()).optional(),
          })
          .nullable(),
      }),
    ).then(({ lastContactAt, report }) => ({
      lastContactAt,
      outcomes: report?.declarations ?? [],
      running: runningConditions(report?.objects ?? []),
      connectorVersion: report?.connector?.version,
    })),
  );
}

/** What New bot offers of an instance, as its connector last told garam. */
export type PlaceReport = {
  /** Null where no request of the instance ever reached garam. */
  lastContactAt: string | null;
  /** The namespaces the connector acts in, in its report's order. */
  namespaces: string[];
  /**
   * The names of its WorkspaceClasses, sorted and each once, whichever
   * namespace holds one. A Bot names its workspace's class by name
   * (garam-bot declaration v1alpha1).
   */
  classes: string[];
};

/** An instance's latest report, as far as declaring a bot on it needs. */
export function lookupPlaceReport(
  org: string,
  installation: string,
  instance: string,
): Promise<RefusableRead<PlaceReport>> {
  return refusableRead(
    garamFetchAuthenticated(
      reportPath(org, installation, instance),
      z.object({
        lastContactAt: z.string().nullable(),
        report: z
          .object({
            connector: z.object({ namespaces: z.array(z.string()) }),
            objects: z.array(z.object({ kind: z.string(), name: z.string() })),
          })
          .nullable(),
      }),
    ).then(({ lastContactAt, report }) => ({
      lastContactAt,
      namespaces: report?.connector.namespaces ?? [],
      classes: [
        ...new Set(
          (report?.objects ?? [])
            .filter((o) => o.kind === "WorkspaceClass")
            .map((o) => o.name),
        ),
      ].sort(),
    })),
  );
}
