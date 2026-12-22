import { z } from "zod";

/**
 * The tool a Bot declares in `spec.permissions.tools` to be given the
 * task tools (garam ADR-0383 decision 2). Every bot takes tasks, so the
 * forms declare it and offer no choice.
 */
export const TASK_TOOL = "hub";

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
