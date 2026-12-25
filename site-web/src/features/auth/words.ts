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
    name: "Name",
    email: "Email",
    emailOrUsername: "Email or username",
    emailPasswordRefused: "That email and password do not match an account.",
    forgotPassword: "Forgot your password?",
    backToSignIn: "Back to sign in",
    sendCode: "Send code",
    sendingCode: "Sending…",
    codeSent: "Code sent. Enter it within 10 minutes.",
    codeSentAgain: "New code sent. Enter the code from the new email.",
    providerInstead: (providers: string) =>
      `If you signed up with ${providers}, use that button.`,
    googleOrApple: "Google or Apple",
    code: "Code",
    newPassword: "New password",
    sendAgain: "Send again",
    otherEmail: "Use another email",
    changeAndSignIn: "Change password and sign in",
    changing: "Changing…",
    cancel: "Cancel",
    accountExists:
      "An account already uses this address. Change its password and sign in? Every other device is signed out.",
    accountAbsent: "No account uses this address. Enter a name to create one.",
    emailRefused: "Enter an email address, such as name@example.com.",
    nicknameRefused: "Enter a name of up to 100 characters.",
    nameUnseen: "The name has a character it can't hold.",
    codeIncomplete: "Enter the eight digits from the email.",
    codeRejected:
      "That code isn't right or is no longer good. Check it, or send another.",
    tooManyCodes: "Too many requests. Try again later.",
    mailSuppressed:
      "garam cannot send mail to this address. Use another one, or contact garam.",
    accountErasing: "This account is being deleted.",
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
    name: "이름",
    email: "이메일",
    emailOrUsername: "이메일 또는 사용자 이름",
    emailPasswordRefused: "이메일이나 비밀번호가 맞지 않습니다.",
    forgotPassword: "비밀번호를 잊었나요?",
    backToSignIn: "로그인으로 돌아가기",
    sendCode: "코드 보내기",
    sendingCode: "보내는 중…",
    codeSent: "코드를 보냈습니다. 10분 안에 입력하세요.",
    codeSentAgain: "새 코드를 보냈습니다. 새 메일의 코드를 입력하세요.",
    providerInstead: (providers: string) =>
      `${providers}로 가입했다면 그 단추로 로그인하세요.`,
    googleOrApple: "Google이나 Apple",
    code: "코드",
    newPassword: "새 비밀번호",
    sendAgain: "다시 보내기",
    otherEmail: "다른 이메일 쓰기",
    changeAndSignIn: "비밀번호 바꾸고 로그인",
    changing: "바꾸는 중…",
    cancel: "취소",
    accountExists:
      "이 주소의 계정이 이미 있습니다. 비밀번호를 바꾸고 로그인할까요? 다른 기기는 모두 로그아웃됩니다.",
    accountAbsent: "이 주소의 계정이 없습니다. 이름을 적으면 새로 만듭니다.",
    emailRefused: "name@example.com 같은 이메일 주소를 입력하세요.",
    nicknameRefused: "이름을 100자 안으로 입력하세요.",
    nameUnseen: "이름에 쓸 수 없는 문자가 있습니다.",
    codeIncomplete: "메일에 있는 숫자 여덟 자리를 입력하세요.",
    codeRejected:
      "코드가 맞지 않거나 더는 쓸 수 없습니다. 다시 확인하거나 새로 보내세요.",
    tooManyCodes: "요청이 많습니다. 잠시 뒤 다시 해 주세요.",
    mailSuppressed:
      "이 주소로는 메일을 보낼 수 없습니다. 다른 주소를 쓰거나 garam에 문의하세요.",
    accountErasing: "이 계정은 삭제되고 있습니다.",
  },
} satisfies Record<
  Locale,
  Record<string, string | ((providers: string) => string)>
>;
