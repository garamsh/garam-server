import type { MessageKey } from "@/lib/messages";
import {
  addGroupMember,
  addProjectMember,
  removeGroupMember,
  removeProjectMember,
} from "@/features/orgs/actions";

/** What holds memberships: a group or a project, by id and name. */
export type MembershipScope = {
  kind: "team" | "project";
  id: string;
  name: string;
};

/**
 * How each kind is written to: the catalogue keys naming it in a
 * sentence, the form field the actions read its id from, and the
 * actions themselves. The naming lives in the catalogue so the
 * sentences read in the reader's language (ADR-0256).
 */
export const SCOPE_KIND = {
  team: {
    noun: "console.membership.noun.group" satisfies MessageKey,
    plural: "console.membership.plural.groups" satisfies MessageKey,
    field: "group",
    add: addGroupMember,
    remove: removeGroupMember,
  },
  project: {
    noun: "console.membership.noun.project" satisfies MessageKey,
    plural: "console.membership.plural.projects" satisfies MessageKey,
    field: "project",
    add: addProjectMember,
    remove: removeProjectMember,
  },
} as const;
