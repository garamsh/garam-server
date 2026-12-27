import { z } from "zod";

/**
 * The tool a Bot declares in `spec.permissions.tools` to be given the
 * task tools (garam ADR-0383 decision 2). A cluster's connector that
 * serves them to every bot says so in its report (garam ADR-0386);
 * for an earlier one the forms declare it, since every bot takes tasks.
 */
export const TASK_TOOL = "hub";

/**
 * Whether a declared tool is garam's own: the task tool with no server
 * of its own. One of that name naming a server reaches outside garam.
 */
export function isGaramTool(tool: { name: string; server?: unknown }) {
  return tool.name === TASK_TOOL && tool.server === undefined;
}

const Permissions = z.looseObject({
  tools: z.array(z.looseObject({ name: z.string() })).optional(),
});

/**
 * A declaration's permissions with the task tool among its tools. An
 * entry already of that name is kept as it was written.
 */
export function withTaskTool(permissions: unknown) {
  const held = Permissions.parse(permissions ?? {});
  const tools = held.tools ?? [];
  if (tools.some((tool) => tool.name === TASK_TOOL)) return held;
  return { ...held, tools: [...tools, { name: TASK_TOOL }] };
}
