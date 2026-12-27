// The form `BotHosts` takes in platform/api/openapi.yaml: a DNS name,
// at most 64 of them.
const HOST = /^([a-z0-9]([-a-z0-9]*[a-z0-9])?\.)*[a-z]([-a-z0-9]*[a-z0-9])?$/;

/** How many hosts an organization's list takes. */
export const MAX_BOT_HOSTS = 64;

/** Whether `host` is a name garam takes into the list. */
export function isBotHost(host: string): boolean {
  return host.length <= 253 && HOST.test(host);
}

/**
 * The hosts a person typed, one a line, a comma or a space apart as
 * well: lowercased, each once, in the order written.
 */
export function typedHosts(text: string): string[] {
  return [...new Set(text.toLowerCase().split(/[\s,]+/))].filter(Boolean);
}
