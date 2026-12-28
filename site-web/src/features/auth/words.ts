import { PASSWORD_MIN_LENGTH } from "@garam/platform-sdk-ts/password-credentials";

import type { Locale } from "@/lib/locale";

/**
 * A way to sign in, by its name and as what somebody signs in with, which
 * takes a particle in Korean (`kinds.ts`).
 */
type Named = { name: string; by: string };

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
    appleContinue: "Continue with Apple",
    googleContinue: "Continue with Google",
    or: "or",
    termsBefore: "I agree to the ",
    terms: "Terms of Service",
    termsAfter: "",
    termsHref: "/terms",
    termsUnconfirmed: "Agree to the Terms of Service to create an account.",
    checkEmail: "Check your email",
    confirm: "Confirm",
    existsTitle: "You already have an account",
    existsBody:
      "Change its password to the one you just typed and sign in? Every other device is signed out.",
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
    erasedOn: (day: string) => `This account will be erased on ${day}.`,
    account: (name: string) => `Account: ${name}`,
    notErasedYet: "Not erased yet because of:",
    handOverFirst:
      "Keep the account, hand these over or delete them, then ask again.",
    keepAccount: "Keep account",
    keepingAccount: "Keeping…",
    signOut: "Sign out",
    oauthCancelled:
      "Sign-in was cancelled at the provider. Choose a way in to try again.",
    oauthFailed:
      "The provider did not complete the sign-in. Try again, or use another way in.",
    tooManySignIns:
      "Too many sign-ins were started from your network. Wait a few minutes, then try again.",
    haveAccount: "Already have an account?",
    termsNote:
      "By creating an account, you agree to the {terms}. Please also read the {privacy}.",
    termsNoteAnother:
      "By creating a new account, you agree to the {terms}. Please also read the {privacy}.",
    privacy: "Privacy Policy",
    privacyHref: "/privacy",
    knownTitle: "An account already uses this email",
    knownBody: ({ by, name }: Named) =>
      `It was made with ${by}. Sign in to it to use ${name} as well.`,
    connect: "Sign in and connect",
    newAccount: "Create a new account",
    elsewhereBody: ({ by }: Named) =>
      `It was made with ${by}. Sign in to it to add a password.`,
    ways: "Sign-in methods",
    backToAccount: "Back to my account",
    otherAccount: "This browser is signed in to a different account",
    backToWays: "Back to sign-in methods",
    add: "Connect",
    adding: "Connecting…",
    addNamed: ({ name }: Named) => `Connect ${name}`,
    remove: "Disconnect",
    removing: "Disconnecting…",
    removeNamed: ({ name }: Named) => `Disconnect ${name}`,
    added: ({ name }: Named) => `${name} sign-in was connected.`,
    removed: ({ name }: Named) => `${name} sign-in was disconnected.`,
    onlyWay: "The only method cannot be disconnected.",
    askAdd: ({ name, account }: Named & { account: string }) =>
      `Connect ${name} sign-in to the account ${account}?`,
    askWhose: ({ name, by, person }: Named & { person: string }) =>
      `This is the ${name} account of ${person}. You can sign in with ${by} from now on.`,
    askNameless: ({ by }: Named) => `You can sign in with ${by} from now on.`,
    addEmail: "Connect an email",
    askRemove: ({ name }: Named) => `Disconnect ${name} sign-in?`,
    removeBody: ({ by }: Named) =>
      `Devices signed in with ${by} are signed out.`,
    removeWithPassword: ({ by }: Named) =>
      `Devices signed in with ${by} are signed out, and the password is deleted.`,
    cannotRemove: "This cannot be disconnected now",
    otherWay: ({ by }: Named) =>
      `You are signed in with ${by}. Sign in another way first to disconnect it.`,
    signInAgain: "Sign in again",
    addedRecently:
      "A method can disconnect others seven days after it was connected.",
    cannotAdd: "This cannot be connected",
    notThisAccount: "This cannot be connected to this account",
    sameEmailAccount: "Sign in to the account made with the same email.",
    wayElsewhere: ({ name }: Named) =>
      `Another account uses this ${name} account. Accounts cannot be merged.`,
    emailElsewhere:
      "Another account uses this email. Accounts cannot be merged.",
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
    appleContinue: "Apple로 계속하기",
    googleContinue: "Google 계정으로 계속하기",
    or: "또는",
    termsBefore: "",
    terms: "이용약관",
    termsAfter: "에 동의합니다",
    termsHref: "/terms/ko",
    termsUnconfirmed: "이용약관에 동의해야 계정을 만들 수 있습니다.",
    checkEmail: "이메일 확인",
    confirm: "확인",
    existsTitle: "이미 계정이 있습니다",
    existsBody:
      "방금 적은 비밀번호로 바꾸고 로그인할까요? 다른 기기는 모두 로그아웃됩니다.",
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
    erasedOn: (day: string) => `이 계정은 ${day}에 삭제됩니다.`,
    account: (name: string) => `계정: ${name}`,
    notErasedYet: "이 조직 때문에 아직 삭제되지 않았습니다:",
    handOverFirst:
      "계정을 유지하고, 소유권을 넘기거나 조직을 삭제한 뒤 다시 신청하세요.",
    keepAccount: "계정 유지",
    keepingAccount: "되돌리는 중…",
    signOut: "로그아웃",
    oauthCancelled: "로그인을 취소했습니다. 다시 하려면 방법을 고르세요.",
    oauthFailed:
      "로그인이 끝나지 않았습니다. 다시 시도하거나 다른 방법을 쓰세요.",
    tooManySignIns:
      "이 네트워크에서 로그인을 너무 많이 시작했습니다. 몇 분 뒤에 다시 시도하세요.",
    haveAccount: "이미 계정이 있나요?",
    termsNote:
      "계정을 만들면 {terms}에 동의하게 됩니다. {privacy}도 확인해 주세요.",
    termsNoteAnother:
      "새 계정을 만들면 {terms}에 동의하게 됩니다. {privacy}도 확인해 주세요.",
    privacy: "개인정보 처리방침",
    privacyHref: "/privacy/ko",
    knownTitle: "이 이메일로 만든 계정이 있습니다",
    knownBody: ({ by, name }: Named) =>
      `${by} 만들었습니다. 로그인하면 ${name}도 함께 쓸 수 있습니다.`,
    connect: "로그인해서 연결",
    newAccount: "새 계정 만들기",
    elsewhereBody: ({ by }: Named) =>
      `${by} 만든 계정입니다. 로그인한 뒤 비밀번호를 추가할 수 있습니다.`,
    ways: "로그인 방법",
    backToAccount: "내 계정으로 돌아가기",
    otherAccount: "이 브라우저는 다른 계정으로 로그인되어 있습니다",
    backToWays: "로그인 방법으로 돌아가기",
    add: "연결",
    adding: "연결하는 중…",
    addNamed: ({ name }: Named) => `${name} 연결`,
    remove: "연결 해제",
    removing: "해제하는 중…",
    removeNamed: ({ name }: Named) => `${name} 연결 해제`,
    added: ({ name }: Named) => `${name} 로그인을 연결했습니다.`,
    removed: ({ name }: Named) => `${name} 로그인 연결을 해제했습니다.`,
    onlyWay: "하나뿐인 방법은 연결을 해제할 수 없습니다.",
    askAdd: ({ name, account }: Named & { account: string }) =>
      `${account} 계정에 ${name} 로그인을 연결할까요?`,
    askWhose: ({ name, by, person }: Named & { person: string }) =>
      `${person}의 ${name} 계정입니다. 다음부터 ${by}도 로그인할 수 있습니다.`,
    askNameless: ({ by }: Named) => `다음부터 ${by}도 로그인할 수 있습니다.`,
    addEmail: "이메일 연결",
    askRemove: ({ name }: Named) => `${name} 로그인 연결을 해제할까요?`,
    removeBody: ({ by }: Named) => `${by} 로그인한 기기는 로그아웃됩니다.`,
    removeWithPassword: ({ by }: Named) =>
      `${by} 로그인한 기기는 로그아웃되고, 비밀번호도 지워집니다.`,
    cannotRemove: "지금은 연결을 해제할 수 없습니다",
    otherWay: ({ by }: Named) =>
      `${by} 로그인한 상태입니다. 다른 방법으로 로그인한 뒤 연결을 해제할 수 있습니다.`,
    signInAgain: "다시 로그인",
    addedRecently:
      "이 방법은 연결한 지 7일이 지나야 다른 방법의 연결을 해제할 수 있습니다.",
    cannotAdd: "연결할 수 없습니다",
    notThisAccount: "이 계정에는 연결할 수 없습니다",
    sameEmailAccount: "같은 이메일로 만든 계정으로 로그인해 주세요.",
    wayElsewhere: ({ name }: Named) =>
      `다른 계정에서 쓰는 ${name} 계정입니다. 계정을 합칠 수는 없습니다.`,
    emailElsewhere:
      "다른 계정에서 쓰는 이메일입니다. 계정을 합칠 수는 없습니다.",
  },
} satisfies Record<Locale, Record<string, unknown>>;
