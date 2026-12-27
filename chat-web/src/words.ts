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
  approve:
    "To use this browser, open garam on your phone or PC, choose to add a browser, and check by two numbers.",
  chooseNumbers: "On the other device, choose to check by two numbers.",
  typeThere: "Type this number on your other device.",
  typeHere: "Then type the number it shows",
  check: "Check",
  confirm: "Confirm this browser on your other device.",
  approved: "This browser is approved.",
  wrongNumber: "The number did not match, so the approval ended.",
  tooMany: "Too many wrong numbers. Try again in an hour.",
  notApproved: "This browser was not approved.",
  stale:
    "This browser is no longer on your list. Sign out, then sign in again.",
  newList:
    "A new list of devices was begun, and this browser is not on it. Sign out, then sign in again.",
  ended: "The approval is over. Start again on the other device.",
  forgetFailed: "Could not delete this browser's keys. Press sign out again.",
  olderList:
    "garam gave an older list of devices than this browser has, so it was not taken.",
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
  approve:
    "이 브라우저를 쓰려면 휴대폰이나 PC의 garam에서 브라우저 추가를 고르고, 두 숫자로 확인하세요.",
  chooseNumbers: "다른 기기에서 두 숫자로 확인하기를 고르세요.",
  typeThere: "다른 기기에 이 숫자를 입력하세요.",
  typeHere: "그다음 다른 기기에 나온 숫자를 입력하세요",
  check: "확인",
  confirm: "다른 기기에서 이 브라우저를 확인해 주세요.",
  approved: "이 브라우저가 승인되었습니다.",
  wrongNumber: "숫자가 맞지 않아 승인이 끝났습니다.",
  tooMany: "숫자를 여러 번 틀렸습니다. 한 시간 뒤에 다시 하세요.",
  notApproved: "이 브라우저가 승인되지 않았습니다.",
  stale: "이 브라우저는 기기 목록에 없습니다. 로그아웃한 뒤 다시 로그인하세요.",
  newList:
    "기기 목록을 새로 시작해서 이 브라우저는 그 목록에 없습니다. 로그아웃한 뒤 다시 로그인하세요.",
  ended: "승인이 끝났습니다. 다른 기기에서 다시 시작하세요.",
  forgetFailed:
    "이 브라우저의 키를 지우지 못했습니다. 로그아웃을 다시 눌러 주세요.",
  olderList:
    "garam이 이 브라우저가 가진 것보다 예전 기기 목록을 보내서 받지 않았습니다.",
};

export type Words = typeof en;

export function wordsFor(language: string): Words {
  return language.toLowerCase().startsWith("ko") ? ko : en;
}
