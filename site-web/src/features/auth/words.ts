import { PASSWORD_MIN_LENGTH } from "@garam/platform-sdk-ts/password-credentials";

import type { Locale } from "@/lib/locale";

/**
 * What the ways in say, in each language the site serves (ADR-0361).
 * The provider titles are the ones each provider approves for its
 * button in that language.
 */
export const AUTH_WORDS = {
  en: {
    apple: "Sign in with Apple",
    google: "Sign in with Google",
    withPassword: "Sign in with password",
    username: "Username",
    password: "Password",
    showPassword: "Show password",
    hidePassword: "Hide password",
    signIn: "Sign in",
    signingIn: "Signing in…",
    usernameHint: "Lowercase letters, digits, hyphens. Cannot be changed.",
    passwordHint: `At least ${PASSWORD_MIN_LENGTH} characters.`,
    createAccount: "Create account",
    creating: "Creating…",
    ageConfirmed: "I am 14 or older",
    ageUnconfirmed: "Confirm that you are 14 or older to create an account.",
  },
  ko: {
    apple: "Apple로 로그인",
    google: "Google 계정으로 로그인",
    withPassword: "비밀번호로 로그인",
    username: "사용자 이름",
    password: "비밀번호",
    showPassword: "비밀번호 보기",
    hidePassword: "비밀번호 숨기기",
    signIn: "로그인",
    signingIn: "로그인 중…",
    usernameHint: "영문 소문자, 숫자, 하이픈. 나중에 바꿀 수 없습니다.",
    passwordHint: `${PASSWORD_MIN_LENGTH}자 이상.`,
    createAccount: "계정 만들기",
    creating: "만드는 중…",
    ageConfirmed: "만 14세 이상입니다",
    ageUnconfirmed: "만 14세 이상인지 확인해야 계정을 만들 수 있습니다.",
  },
} satisfies Record<Locale, Record<string, string>>;
