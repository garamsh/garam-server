/**
 * Whether `input` reads as an address garam could mail to: ASCII, with
 * something on each side of one `@`. garam holds the whole rule.
 */
export function isAddress(input: string): boolean {
  return /^[!-?A-~]+@[!-?A-~]+$/u.test(input.trim());
}
