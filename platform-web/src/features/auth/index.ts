/**
 * The auth feature's surface for a Server Component: who is signed in
 * and their sessions; nothing else under `features/auth/` is public.
 * The ways in are the site's (ADR-0131). The way out is a Server
 * Action, declared in `actions.ts` — reaching this file from a client
 * module would pull the server-only backend client into the browser
 * bundle.
 */
export { accountPath, appAccountOf, ACCOUNT_PATH } from "./account-path";
export { DELETE_ACCOUNT_PATH } from "./delete-account-path";
export { lookupMyDeletion, type AccountDeletion } from "./api/account-deletion";
export { getSession, type SignInChange, type User } from "./api/get-session";
export {
  listMySessions,
  signedInJustNow,
  type Session,
  type SessionsRead,
} from "./api/sessions";
export { listProviders } from "./api/list-providers";
export {
  listMySignIns,
  type SignInKind,
  type SignInWay,
} from "./api/sign-in-ways";
export { readNotifications } from "./api/notification-preferences";
