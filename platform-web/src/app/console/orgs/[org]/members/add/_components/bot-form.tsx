"use client";

import { ChevronRight } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import {
  type ReactNode,
  startTransition,
  useActionState,
  useId,
  useState,
} from "react";

import { Banner } from "@garam/design/components/banner";
import { roleOf } from "@garam/design/roles/catalog.ts";
import {
  EMPTY_DRAFT,
  instructionsOf,
  type RoleDraft,
} from "@garam/design/roles/draft.ts";
import {
  type Choice,
  type Choices,
  FormRow,
  RoleForm,
} from "@garam/design/roles/form.tsx";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import {
  declareBot,
  giveBotParts,
  type BotParts,
  type DeclareBotState,
} from "@/features/orgs/actions";
import type { BotPlace, ModelRoute } from "@/features/orgs";
import { useHydrated } from "@/hooks/use-hydrated";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";
import { refuseUnsent } from "@/lib/unsent-action";

import { keepParts } from "../../../../../_components/bot-parts-kept";
import { ModelHelp } from "../../../../../_components/model-help";
import { orgHref } from "../../../../../_components/navigation";
import { PageHeader } from "../../../../../_components/page-header";
import {
  EngineModelField,
  EngineRouteFields,
  RouteInput,
  useEngine,
} from "../../../agents/_components/engine-fields";

/** What a bot can be made with here, as the caller may read and give it. */
export type BotSetup = {
  places: BotPlace[];
  /**
   * The namespaces each place's connector reported, by
   * `<installation>/<instance>`; a place absent or with none has its
   * namespace typed.
   */
  namespaces: Record<string, string[]>;
  /** The places, keyed as `namespaces`, that never reached garam. */
  unconnected: string[];
  /** The clusters' model routes, or null where they could not be read. */
  routes: ModelRoute[] | null;
  /** The engine garam makes a new bot with, where it said one. */
  defaultEngine?: string;
  /** Whether this person registers clusters, so may add a model. */
  canManage: boolean;
  /** The teams the caller may add a member to. */
  teams: { value: string; label: string }[];
  /**
   * The organization's connections and the apps it can connect; null
   * where the caller may not give one.
   */
  connectors: {
    held: { name: string; provider: string; allBots: boolean }[];
    offered: string[];
  } | null;
};

const SELECT = "h-9 min-w-55 rounded-lg border border-input bg-background px-3";
const idle: DeclareBotState = { status: "idle" };

/**
 * A bot, made by its role (ADR-0354: the one place one is made). The
 * role fills in the name and the instructions alone; a connector or a
 * team is given only where the person selects it.
 */
export function BotForm({
  org,
  setup,
  kinds,
  cancel,
}: {
  org: string;
  setup: BotSetup;
  kinds: ReactNode;
  cancel: ReactNode;
}) {
  const t = useTranslator();
  const locale = useLocale() === "ko" ? "ko" : "en";
  const router = useRouter();
  const id = useId();
  const hydrated = useHydrated();
  const { places, namespaces, unconnected, routes, connectors } = setup;

  const [draft, setDraft] = useState<RoleDraft>(EMPTY_DRAFT);
  const [team, setTeam] = useState("");
  const [placeKey, setPlaceKey] = useState(() =>
    keyOf(places.find((p) => !unconnected.includes(keyOf(p))) ?? places[0]),
  );
  const place = places.find((p) => keyOf(p) === placeKey) ?? places[0];
  const watched = namespaces[keyOf(place)] ?? [];
  // A namespace chosen on one cluster says nothing of another's.
  const [picked, setPicked] = useState<{ place: string; name: string }>();
  const namespace =
    picked?.place === placeKey ? picked.name : (watched[0] ?? "");
  const setNamespace = (name: string) => setPicked({ place: placeKey, name });
  const engine = useEngine(routes, place.instance, {
    harness: setup.defaultEngine,
  });
  const { harness, known, here, usable, allDown, blocked } = engine;

  const role = roleOf(draft.role);
  // A bot of a cluster is named by a DNS label, so a role's name is its
  // English one in either language.
  const roleName = role?.botName?.en ?? "";
  const name = (draft.name ?? roleName).trim();
  const instructions = instructionsOf(draft, locale).trim();
  // What the bot is said to be for: its role's line, or for a role the
  // person wrote the first line of it.
  const purpose = Array.from(
    role && role.key !== "custom"
      ? role.line[locale]
      : instructions.split("\n")[0]!,
  )
    .slice(0, 256)
    .join("");
  // Only what is offered now.
  const selected = draft.connectors.filter((one) =>
    connectors?.held.some((each) => each.name === one && !each.allBots),
  );

  const [unkept, setUnkept] = useState<{ page: string; names: string[] }>();
  const [state, formAction, pending] = useActionState(
    async (previous: DeclareBotState, form: FormData) => {
      const next = await refuseUnsent(declareBot)(previous, form);
      if (next.status !== "declared") return next;
      const parts = new FormData();
      parts.set("org", org);
      parts.set("bot", next.id);
      const chosen = form.getAll("connection").map(String);
      for (const one of chosen) parts.append("connection", one);
      const group = String(form.get("team") ?? "");
      if (group) parts.set("team", group);
      let missing: BotParts = {
        connections: chosen,
        team: group || undefined,
      };
      if (chosen.length > 0 || group) {
        try {
          missing = await giveBotParts(parts);
        } catch (error) {
          console.error(error);
        }
      }
      const page = `${orgHref(org, "agents")}/${next.id}`;
      const rest = {
        connections: missing.connections,
        team: setup.teams
          .filter((each) => each.value === missing.team)
          .map((each) => ({ value: each.value, name: each.label }))[0],
      };
      // Where the tab cannot keep it, it is said here, to be given by hand.
      if (keepParts(org, next.id, rest)) router.push(page);
      else {
        setUnkept({
          page,
          names: [...rest.connections, ...(rest.team ? [rest.team.name] : [])],
        });
      }
      return next;
    },
    idle,
  );
  // The name garam refused is the one that was sent.
  const [sentName, setSentName] = useState("");
  const noRoute =
    (known && here.length === 0) || state.status === "noModelRoute";

  const offered = connectorChoices();
  function connectorChoices(): Choices | undefined {
    if (!connectors) return undefined;
    const row = (one: (typeof connectors.held)[number], line: string) => ({
      id: one.name,
      name: one.name,
      line,
      ...(one.allBots
        ? {
            trailing: (
              <span className="text-muted-foreground">
                {t("addMember.everyBot")}
              </span>
            ),
          }
        : { checked: draft.connectors.includes(one.name) }),
    });
    const listed = new Set<string>();
    const suggested = (role?.connectors ?? []).flatMap((one): Choice[] => {
      const own = connectors.held.filter((each) => each.provider === one.key);
      for (const each of own) listed.add(each.name);
      if (own.length > 0) {
        return own.map((each) => ({
          ...row(each, one.line[locale]),
          name: own.length > 1 ? `${one.name} (${each.name})` : one.name,
        }));
      }
      // One this deployment cannot connect is not shown.
      return connectors.offered.includes(one.key)
        ? [
            {
              id: one.key,
              name: one.name,
              line: one.line[locale],
              trailing: (
                <Button asChild variant="outline" size="sm">
                  <Link href={orgHref(org, "connectors")}>
                    {t("addMember.connect")}
                  </Link>
                </Button>
              ),
            },
          ]
        : [];
    });
    const others = connectors.held.filter((each) => !listed.has(each.name));
    return {
      rows: [
        ...suggested,
        ...others
          .filter((each) => draft.connectors.includes(each.name))
          .map((each) => row(each, "")),
      ],
      more: others
        .filter(
          (each) => !each.allBots && !draft.connectors.includes(each.name),
        )
        .map((each) => ({ id: each.name, name: each.name })),
      toggle: (chosen, on) =>
        setDraft({
          ...draft,
          connectors: on
            ? [...draft.connectors, chosen]
            : draft.connectors.filter((each) => each !== chosen),
        }),
    };
  }

  const made = state.status === "declared";
  return (
    // Submitted by hand: React clears a form given an action once it
    // answers, and a refused one keeps what was chosen.
    <form
      onSubmit={(event) => {
        event.preventDefault();
        setSentName(name);
        const form = new FormData(event.currentTarget);
        startTransition(() => formAction(form));
      }}
      data-add-bot=""
    >
      <PageHeader title={t("addMember.title")}>
        {cancel}
        <Button
          type="submit"
          disabled={
            !hydrated ||
            pending ||
            made ||
            !role ||
            !name ||
            !instructions ||
            blocked
          }
        >
          {pending ? t("addMember.creatingBot") : t("addMember.createBot")}
        </Button>
      </PageHeader>
      {unkept && (
        <Banner
          tone="warn"
          title={t("addMember.partsMissing", {
            names: unkept.names.join(", "),
          })}
          action={
            <Button asChild variant="outline">
              <Link href={unkept.page}>{t("addMember.openBot")}</Link>
            </Button>
          }
        >
          {t("addMember.partsByHand")}
        </Banner>
      )}
      <input type="hidden" name="org" value={org} />
      <input type="hidden" name="installation" value={place.installation} />
      <input type="hidden" name="instance" value={place.instance} />
      <input type="hidden" name="name" value={name} />
      <input type="hidden" name="role" value={purpose} />
      <input type="hidden" name="instructions" value={instructions} />
      <input type="hidden" name="team" value={team} />
      {selected.map((one) => (
        <input key={one} type="hidden" name="connection" value={one} />
      ))}
      {noRoute && (
        <Banner tone="warn" title={t("orgBots.noModelRoute")}>
          <ModelHelp canManage={setup.canManage} />
        </Banner>
      )}
      {here.length > 0 && usable.length === 0 && (
        <Banner tone="warn" title={t("orgBots.noKeyForEngine", { harness })}>
          <ModelHelp canManage={setup.canManage} />
        </Banner>
      )}
      {allDown && (
        <Banner tone="warn" title={t("orgBots.noUsableModel")}>
          <ModelHelp canManage={setup.canManage} />
        </Banner>
      )}
      {state.status === "error" && (
        <Banner tone="danger" title={state.message} />
      )}
      {state.status === "invalid" && (
        <Banner tone="danger" title={t("orgBots.invalid")} />
      )}
      <div data-add-member="">
        {kinds}
        <RoleForm
          locale={locale}
          words={{
            role: t("addMember.role"),
            change: t("addMember.roleChange"),
            name: t("addMember.name"),
            instructions: t("addMember.instructions"),
            instructionsHint: t("addMember.instructionsHint"),
            connectors: t("addMember.connectors"),
            suggested: t("addMember.suggested"),
            skills: "",
            automation: "",
            add: t("addMember.add"),
            addConnector: t("addMember.addConnector"),
            addSkill: "",
          }}
          draft={{ ...draft, name: draft.name ?? roleName }}
          change={(next) =>
            setDraft({
              ...next,
              // A name left as the role wrote it follows the next role.
              name: next.name === roleName ? undefined : next.name,
            })
          }
          connectors={offered}
          nameError={
            state.status === "nameTaken" && name === sentName
              ? t("addMember.nameTaken")
              : undefined
          }
          afterName={
            <>
              <p data-name-hint="">{t("addMember.nameHint")}</p>
              {setup.teams.length > 0 && (
                <FormRow label={t("addMember.team")} htmlFor={`${id}-team`}>
                  <select
                    id={`${id}-team`}
                    value={team}
                    onChange={(event) => setTeam(event.target.value)}
                    disabled={!hydrated}
                    className={SELECT}
                  >
                    <option value="">{t("addMember.noTeam")}</option>
                    {setup.teams.map((one) => (
                      <option key={one.value} value={one.value}>
                        {one.label}
                      </option>
                    ))}
                  </select>
                </FormRow>
              )}
            </>
          }
        >
          <FormRow label={t("addMember.runsOn")} htmlFor={`${id}-place`}>
            <select
              id={`${id}-place`}
              value={placeKey}
              onChange={(event) => setPlaceKey(event.target.value)}
              disabled={!hydrated}
              className={SELECT}
            >
              {places.map((p) => (
                <option key={keyOf(p)} value={keyOf(p)}>
                  {unconnected.includes(keyOf(p))
                    ? t("orgBots.placeUnconnected", { place: p.name })
                    : p.name}
                </option>
              ))}
            </select>
          </FormRow>
          <FormRow label={t("addMember.model")}>
            <div data-model="">
              <EngineModelField engine={engine} />
            </div>
          </FormRow>
          <FormRow>
            {/* Folded, its fields are still sent. */}
            <details
              open={!known || watched.length === 0 || undefined}
              className="group w-full"
            >
              <summary className="flex cursor-pointer list-none items-center gap-2 text-sm font-medium [&::-webkit-details-marker]:hidden">
                <ChevronRight
                  aria-hidden
                  className="size-4 group-open:rotate-90"
                />
                {t("addMember.more")}
              </summary>
              <div className="mt-3 flex max-w-md flex-col gap-4">
                <EngineRouteFields engine={engine} />
                {!known && <RouteInput key={placeKey} />}
                {watched.length > 1 ? (
                  <label className="flex flex-col gap-1.5">
                    <span>{t("orgBots.namespace")}</span>
                    <select
                      name="namespace"
                      value={namespace}
                      onChange={(event) => setNamespace(event.target.value)}
                      disabled={!hydrated}
                      className={SELECT}
                    >
                      {watched.map((each) => (
                        <option key={each} value={each}>
                          {each}
                        </option>
                      ))}
                    </select>
                  </label>
                ) : (
                  <label className="flex flex-col gap-1.5">
                    <span>{t("orgBots.namespace")}</span>
                    <Input
                      name="namespace"
                      value={namespace}
                      onChange={(event) => setNamespace(event.target.value)}
                      required
                      disabled={!hydrated}
                    />
                  </label>
                )}
              </div>
            </details>
          </FormRow>
        </RoleForm>
      </div>
    </form>
  );
}

function keyOf(place: BotPlace): string {
  return `${place.installation}/${place.instance}`;
}
