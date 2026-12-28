// What the page says, in Korean where the browser asks for it first and
// in English otherwise.

const en = {
  loading: "Loading…",
  chats: "Chats",
  you: "Me",
  yesterday: "Yesterday",
  unread: (count: number) => `${count} unread`,
  working: "Working",
  online: "Online",
  offline: "Off",
  hostOff: (name: string) => `${name} is off`,
  asOf: (time: string) => `as of ${time}`,
  webOff: "Web access is off",
  limit: "You've opened a lot of chats. More can't be loaded for now.",
  released: "Disconnected",
  reconnect: "Reconnect",
  elsewhereTitle: "Chat is open in another tab",
  elsewhere: "Close that tab to continue here.",
  reconnecting: "Reconnecting to garam",
  clockWrong: "Clocks don't match",
  noHostTitle: "No PC connected",
  noHost:
    'On the PC with your bots, turn on\n"Use from other devices" in garam settings.',
  older: "Show earlier messages",
  readMore: "Read more",
  staysOnHost: "Part of this is read on the PC alone",
  takenBack: "Taken back",
  copy: "Copy",
  chatGone: "This chat is not there any longer.",
  webOffTitle: (name: string) => `"Use on the web" is off on ${name}`,
  webOffText: "Turn it on in garam settings on that PC to continue.",
  releasedTitle: (name: string) =>
    `${name} was disconnected after 30 days without use`,
  releasedText:
    "Your chats are still on the PC. To reconnect, approve this browser again.",
  releasedOthers: "Your other PCs will reconnect too.",
  clockTitle: (name: string) =>
    `The clocks on ${name} and this device don't match`,
  clockText: "Set both to the correct time to continue.",
  againTitle: "Approve this browser again?",
  again: "You'll sign out, sign in and approve it again.",
  againOthers: "Your other PCs will reconnect too.",
  signedOut: "Sign in to open your chats.",
  signIn: "Sign in",
  privacy: "Privacy policy",
  privacyAt: "/privacy",
  signOut: "Sign out",
  signOutFailed: "Could not sign out. You are still signed in.",
  forgetFailed: "Could not delete this browser's keys. Press sign out again.",
  account: (name: string) => `Account: ${name}`,
  unreachable: "Could not reach garam.",
  retry: "Try again",
  waitTitle: "Start on a device you use",
  wait: "In garam's settings on your PC or phone,\nadd this browser as a device.",
  waiting: "Waiting for your device",
  unsaid: "A device you use is adding one.\nPress below if it is this browser.",
  addThis: "Add this browser",
  claimedTitle: "Sign out and sign in again",
  claimed:
    "This sign-in had a device whose keys are no longer in this browser,\nso it cannot be allowed again as it is.",
  keeps:
    "This browser will keep keys and recent chats.\nBest used on a computer of your own.",
  byCode: "Connect by QR code",
  byNumbers: "Connect by numbers",
  noDevice: "I have none of my devices",
  scanTitle: "Scan with your phone",
  scan: 'In the settings of the garam app on your phone,\npress "Add a device" and choose a browser.',
  codeLabel: "The code to scan",
  left: (minutes: number, seconds: number) => `${minutes}m ${seconds}s left`,
  connectTitle: "Connect to your device",
  typeThere: "The number to type on your device",
  typeHere: "The number your device shows",
  cancel: "Cancel",
  connectTo: (name: string) => `Connect to ${name}?`,
  alsoThere: "Allow it on your device too.",
  alsoOnPhone: "Allow it on your phone too.",
  connect: "Connect",
  allowThere: "Allow it on your device",
  waitingFor: (name: string) => `Waiting for ${name}`,
  approved: "This browser is allowed.",
  wrongTitle: "The numbers differed, so it stopped",
  wrong: "Start again with new numbers\non your device and in this browser.",
  lateTitle: "Two minutes passed, so it stopped",
  late: "Start again\non your device and in this browser.",
  startAgain: "Start again",
  blockedTitle: "Five wrong numbers",
  blocked: "You can try again in an hour.",
  failedTitle: "This browser was not connected",
  failed: "It was not allowed on your device,\nor the connection was lost.",
  untrusted:
    "What arrived did not check out, so it was not taken.\nSomeone may have come between.",
  taken: "This approval was answered somewhere else first.",
  otherKind:
    "Your device was adding another one, not this browser.\nStart again there and here.",
  strandedTitle: "This browser is still on your list",
  stranded:
    "Your device had already allowed it.\nRemove this browser in garam's settings there.",
  kinds: { phone: "Phone", pc: "PC", browser: "Browser" },
  olderList:
    "garam gave an older list of devices than this browser has,\nso it was not taken.",
  lostTitle: "Start anew on a PC or phone",
  lost: "A browser cannot begin a new list of devices.",
  lostHow:
    'Sign in to the garam app on a PC or phone,\nthen press "I have none of my devices".',
  back: "Back",
  removedTitle: "This browser was removed from your devices",
  removed: "To use it again, sign out, then sign in again.",
  newListTitle: "A new list of devices was begun",
  newList:
    "This browser is not on the new list.\nTo use it again, sign out, then sign in again.",
};

// The last syllable of a name decides the particle after it. A name in
// Latin letters is read by how it mostly sounds: "iPhone" closes on a
// consonant, "PC" does not.
function closed(name: string): boolean {
  const last = name.codePointAt(name.length - 1)!;
  if (last >= 0xac00 && last <= 0xd7a3) return (last - 0xac00) % 28 !== 0;
  return /(ne|[lmn])$/i.test(name);
}

const ko: typeof en = {
  loading: "불러오는 중…",
  chats: "채팅",
  you: "나",
  yesterday: "어제",
  unread: (count) => `읽지 않음 ${count}개`,
  working: "일하는 중",
  online: "켜짐",
  offline: "꺼짐",
  hostOff: (name) => `${name} 꺼짐`,
  asOf: (time) => `${time} 기준`,
  webOff: "웹에서 쓰기 꺼짐",
  limit: "대화를 많이 열어 잠시 더 불러올 수 없습니다",
  released: "연결 풀림",
  reconnect: "다시 연결",
  elsewhereTitle: "채팅이 다른 탭에 열려 있습니다",
  elsewhere: "그 탭을 닫으면 여기에서 이어집니다.",
  reconnecting: "garam에 다시 연결하는 중",
  clockWrong: "시계가 맞지 않음",
  noHostTitle: "연결한 PC가 없습니다",
  noHost: '봇이 있는 PC의 garam 설정에서\n"다른 기기에서 쓰기"를 켜세요.',
  older: "이전 메시지 더 보기",
  readMore: "더 읽기",
  staysOnHost: "PC에서만 볼 수 있는 대화가 있습니다",
  takenBack: "취소했습니다",
  copy: "복사",
  chatGone: "이제 없는 대화입니다.",
  webOffTitle: (name) => `${name}의 "웹에서 쓰기"가 꺼져 있습니다`,
  webOffText: "그 PC의 garam 설정에서 켜면 이어집니다.",
  releasedTitle: (name) =>
    `30일 동안 쓰지 않아 ${name}${closed(name) ? "과" : "와"} 연결이 풀렸습니다`,
  releasedText:
    "대화는 PC에 그대로 있습니다. 다시 연결하려면 이 브라우저를 다시 승인해야 합니다.",
  releasedOthers: "다른 PC와의 연결도 새로 시작됩니다.",
  clockTitle: (name) =>
    `${name}${closed(name) ? "과" : "와"} 이 기기의 시계가 다릅니다`,
  clockText: "두 곳의 시간을 맞추면 이어집니다.",
  againTitle: "이 브라우저를 다시 승인할까요?",
  again: "로그아웃한 뒤 다시 로그인하고 승인합니다.",
  againOthers: "다른 PC와의 연결도 새로 시작됩니다.",
  signedOut: "대화를 열려면 로그인하세요.",
  signIn: "로그인",
  privacy: "개인정보 처리방침",
  privacyAt: "/privacy/ko",
  signOut: "로그아웃",
  signOutFailed: "로그아웃하지 못했습니다. 아직 로그인되어 있습니다.",
  forgetFailed:
    "이 브라우저의 키를 지우지 못했습니다. 로그아웃을 다시 눌러 주세요.",
  account: (name) => `계정: ${name}`,
  unreachable: "garam에 연결하지 못했습니다.",
  retry: "다시 시도",
  waitTitle: "쓰던 기기에서 시작해 주세요",
  wait: "쓰던 PC나 휴대폰의 garam 설정에서\n기기에 브라우저를 더해 주세요.",
  waiting: "쓰던 기기를 기다리는 중",
  unsaid: "쓰던 기기에서 기기를 더하고 있습니다.\n이 브라우저라면 눌러 주세요.",
  addThis: "이 브라우저 더하기",
  claimedTitle: "로그아웃한 뒤 다시 로그인하세요",
  claimed:
    "이 로그인에서 쓰던 열쇠가 이 브라우저에 없어\n지금 상태로는 다시 허용할 수 없습니다.",
  keeps:
    "이 브라우저에 열쇠와 최근 대화를 둡니다.\n내 컴퓨터에서만 쓰는 것이 좋습니다.",
  byCode: "QR로 연결",
  byNumbers: "숫자로 연결",
  noDevice: "쓰던 기기가 하나도 없어요",
  scanTitle: "쓰던 휴대폰으로 찍어 주세요",
  scan: '휴대폰의 garam 앱 설정에서\n"기기 더하기"를 누르고 브라우저를 고르세요.',
  codeLabel: "찍을 코드",
  left: (minutes, seconds) => `${minutes}분 ${seconds}초 남음`,
  connectTitle: "쓰던 기기와 연결",
  typeThere: "쓰던 기기에 적을 숫자",
  typeHere: "쓰던 기기에 나온 숫자",
  cancel: "취소",
  connectTo: (name) => `${name}${closed(name) ? "과" : "와"} 연결할까요?`,
  alsoThere: "쓰던 기기에서도 허용을 눌러 주세요.",
  alsoOnPhone: "휴대폰에서도 허용을 눌러 주세요.",
  connect: "연결",
  allowThere: "쓰던 기기에서 허용을 눌러 주세요",
  waitingFor: (name) => `${name}${closed(name) ? "을" : "를"} 기다리는 중`,
  approved: "이 브라우저를 허용했습니다.",
  wrongTitle: "숫자가 달라 연결을 멈췄습니다",
  wrong: "쓰던 기기와 이 브라우저에서\n새 숫자로 다시 시작해 주세요.",
  lateTitle: "2분이 지나 연결을 멈췄습니다",
  late: "쓰던 기기와 이 브라우저에서\n다시 시작해 주세요.",
  startAgain: "다시 시작",
  blockedTitle: "숫자를 다섯 번 틀렸습니다",
  blocked: "한 시간 뒤에 다시 할 수 있습니다.",
  failedTitle: "이 브라우저를 연결하지 못했습니다",
  failed: "쓰던 기기에서 허용하지 않았거나\n연결이 끊겼습니다.",
  untrusted:
    "받은 내용이 확인되지 않아 받지 않았습니다.\n누가 끼어들었을 수 있습니다.",
  taken: "이 승인은 다른 곳에서 먼저 받았습니다.",
  otherKind:
    "쓰던 기기에서 다른 기기를 더하는 중이었습니다.\n다시 시작해 주세요.",
  strandedTitle: "이 브라우저가 기기 목록에 남았습니다",
  stranded:
    "쓰던 기기에서 이미 허용했습니다.\n그 기기의 garam 설정에서 이 브라우저를 빼 주세요.",
  kinds: { phone: "휴대폰", pc: "PC", browser: "브라우저" },
  olderList:
    "garam이 이 브라우저가 가진 것보다 예전 기기 목록을 보내서\n받지 않았습니다.",
  lostTitle: "PC나 휴대폰에서 새로 시작하세요",
  lost: "브라우저에서는 기기 목록을 새로 시작할 수 없습니다.",
  lostHow:
    'PC나 휴대폰의 garam 앱에 로그인한 뒤\n"쓰던 기기가 하나도 없어요"를 누르세요.',
  back: "돌아가기",
  removedTitle: "이 브라우저는 기기 목록에서 빠졌습니다",
  removed: "다시 쓰려면 로그아웃한 뒤 다시 로그인하세요.",
  newListTitle: "기기 목록이 새로 시작되었습니다",
  newList:
    "이 브라우저는 새 목록에 없습니다.\n다시 쓰려면 로그아웃한 뒤 다시 로그인하세요.",
};

export type Words = typeof en;

export function wordsFor(language: string): Words {
  return language.toLowerCase().startsWith("ko") ? ko : en;
}
