/** Marks one drawing of a screen with when the server made it. */
export const stamp = () => `${Date.now()}/${crypto.randomUUID()}`;
