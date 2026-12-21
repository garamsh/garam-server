/** The matcher Next compiles in, which ships without types. */
declare module "next/dist/compiled/path-to-regexp" {
  export function match(
    source: string,
    options?: { decode?: (value: string) => string },
  ): (
    pathname: string,
  ) => false | { params: Record<string, string | string[]> };
}
