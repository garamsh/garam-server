/** The auth feature's Server Actions: what a client module may call. */
export {
  keepAccount,
  signOutOfClosing,
  type KeepAccountState,
} from "./api/account-deletion";
export {
  addEmailSignIn,
  addHeldSignIn,
  removeSignIn,
  type ChangeOutcome,
} from "./api/change-sign-ins";
export { makeHeldAccount } from "./api/held-account";
export {
  requestEmailCode,
  verifyEmailCode,
  type EmailCodeVerification,
  type EmailField,
} from "./api/email-code";
export {
  registerWithPassword,
  type RegisterField,
  type RegisterWithPasswordState,
} from "./api/register-with-password";
export {
  signInWithPassword,
  type SignInWithPasswordState,
} from "./api/sign-in-with-password";
