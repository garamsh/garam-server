/**
 * The auth feature's surface for a Server Component: who is signed in
 * and the ways in; nothing else under `features/auth/` is public. The
 * Server Actions are declared in `actions.ts` — reaching this file from
 * a client module would pull the server-only backend client into the
 * browser bundle.
 */
export { getSession, type AccountDeletion, type User } from "./api/get-session";
export { listProviders } from "./api/list-providers";
export { AuthCard, AuthTitle } from "./components/auth-card";
export { ClosingAccount } from "./components/closing-account";
export { PasswordSignInReveal } from "./components/password-sign-in-reveal";
export { PasswordWayIn } from "./components/password-way-in";
export { offersProvider, ProviderButtons } from "./components/provider-buttons";
export { RegisterOptions } from "./components/register-options";
