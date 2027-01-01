"use client";

import { startTransition, useActionState } from "react";

import { refuseUnsent } from "@/lib/unsent-action";

/** What a write made by one control, with no form of its own, answers. */
export type WriteState =
  | { status: "idle" }
  | { status: "saved" }
  | { status: "error"; message: string };

const idle: WriteState = { status: "idle" };

/** A Server Action a control calls with the same `fields` every time. */
export function useWrite(
  action: (state: WriteState, formData: FormData) => Promise<WriteState>,
  fields: Record<string, string>,
) {
  const [state, dispatch, pending] = useActionState(refuseUnsent(action), idle);
  const send = (more: Record<string, string> = {}) => {
    const data = new FormData();
    for (const [key, value] of Object.entries({ ...fields, ...more })) {
      data.set(key, value);
    }
    startTransition(() => dispatch(data));
  };
  return { state, pending, send };
}

/** What a refused write says, beside its control. */
export function WriteFailure({ state }: { state: WriteState }) {
  return state.status === "error" ? (
    <span role="alert" className="text-destructive">
      {state.message}
    </span>
  ) : null;
}
