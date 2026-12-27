// What the page says, in Korean where the browser asks for it first and
// in English otherwise.

const en = {
  loading: "Loading…",
  signedOut: "Sign in to open your chats.",
  signIn: "Sign in",
  signedIn: (name: string) => `Signed in as ${name}`,
  signOut: "Sign out",
  signOutFailed: "Could not sign out. You are still signed in.",
  unreachable: "Could not reach garam.",
  retry: "Try again",
};

const ko: typeof en = {
  loading: "불러오는 중…",
  signedOut: "대화를 열려면 로그인하세요.",
  signIn: "로그인",
  signedIn: (name) => `${name} 계정으로 로그인함`,
  signOut: "로그아웃",
  signOutFailed: "로그아웃하지 못했습니다. 아직 로그인되어 있습니다.",
  unreachable: "garam에 연결하지 못했습니다.",
  retry: "다시 시도",
};

export type Words = typeof en;

export function wordsFor(language: string): Words {
  return language.toLowerCase().startsWith("ko") ? ko : en;
}
