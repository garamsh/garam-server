/**
 * The landing page anchors, shared by the header nav and the footer.
 * Each link names `/`, so it reaches its section from `/desktop` too.
 */
export const SECTIONS = [
  { id: "organization", label: "Organization" },
  { id: "agents", label: "Agents" },
  { id: "identifiers", label: "Identifiers" },
] as const;
