const TEXT_ACTION = /\b(\w+)\s*::\s*Action\s*::\s*"([^"\\]+)"/g;

// An action has a dot; a role's link has none, and `org.*` is a group.
const ONE_ACTION = /^[^.*]+\.[^.*]+$/;

/** The actions a rule's text names, once each, as the catalogue does. */
export const actionsNamed = (text: string) => [
  ...new Set(
    [...text.matchAll(TEXT_ACTION)].map(
      ([, namespace, id]) => `${namespace.toLowerCase()}:${id}`,
    ),
  ),
];

/**
 * Names that were divided into parts (ADR-0473 decision 18). A rule
 * still says all its parts by one, and no picker offers it.
 */
export const DIVIDED_ACTIONS: readonly string[] = [
  "iam:org.update",
  "iam:org.invite",
  "iam:policy.attach",
];

/**
 * The actions a sound rule names that `asked`, the registry's own list,
 * leaves out: they are declared and no operation asks them yet, so the
 * rule allows and blocks nothing by them. A list not read says nothing.
 */
export const unaskedIn = (text: string, asked: readonly string[]) =>
  asked.length === 0
    ? []
    : actionsNamed(text).filter(
        (action) =>
          ONE_ACTION.test(action) &&
          !asked.includes(action) &&
          !DIVIDED_ACTIONS.includes(action),
      );
