// The words of the domains bots have mail at, in Korean: a record of
// every English word, so one missing here fails the type check.
import type { mailDomainsEn } from "./mail-domains.en";

export const mailDomainsKo: Record<keyof typeof mailDomainsEn, string> = {
  "mailDomains.title": "메일 도메인",
  "mailDomains.subject": "이 조직의 메일 도메인",
  "mailDomains.empty":
    "아직 도메인이 없습니다. 연결하면 봇에게 메일 주소를 줄 수 있습니다.",
  "mailDomains.sendingStopped":
    "이 조직은 메일을 보낼 수 없게 되었습니다. 고객 지원에 문의하세요.",
  "mailDomains.ascii": "DNS에는 {name}(으)로 적습니다",
  "mailDomains.connect": "도메인 연결",
  "mailDomains.connecting": "연결하는 중…",
  "mailDomains.connectBody":
    "봇이 이 도메인의 주소로 메일을 주고받습니다. 추가할 레코드는 다음 화면에 나옵니다.",
  "mailDomains.field": "봇 메일에 쓸 도메인",
  "mailDomains.inUse":
    "{domain}은(는) 이미 메일을 받고 있습니다. 메일이 끊기지 않게 하위 도메인을 쓰세요.",
  "mailDomains.use": "{domain} 쓰기",
  "mailDomains.badName":
    "{domain}은(는) 연결할 수 없습니다. 이름을 확인하세요.",
  "mailDomains.limit":
    "지금은 도메인을 더 추가할 수 없습니다. 하나를 빼거나 나중에 다시 해 보세요.",
  "mailDomains.already": "{domain}은(는) 이미 목록에 있습니다.",
  "mailDomains.state.pending": "레코드 기다리는 중",
  "mailDomains.state.blocked": "아직 연결할 수 없음",
  "mailDomains.state.connected": "연결됨",
  "mailDomains.state.deaf": "메일을 받을 수 없음",
  "mailDomains.state.doubted": "다시 확인하는 중",
  "mailDomains.state.stopped": "메일이 멈춤",
  "mailDomains.state.ended": "연결 안 됨",
  "mailDomains.state.unknown": "작동하지 않음",
  "mailDomains.add":
    "{parent}을(를) 관리하는 곳에 레코드 {count}개를 추가하세요.",
  "mailDomains.addOne": "{parent}을(를) 관리하는 곳에 이 레코드를 추가하세요.",
  "mailDomains.addHint":
    "{parent}에서 이미 쓰는 메일은 전과 같이 됩니다. 몇 분마다 확인하니 이 화면은 닫아도 됩니다.",
  "mailDomains.otherValue":
    "이 도메인은 다른 조직에 연결되어 있습니다. 지금 이 조직의 것이라면 예전 _garam 레코드를 지우고 아래 레코드를 추가하세요.",
  "mailDomains.otherMail":
    "{domain}의 메일이 아직 다른 서비스로 갑니다. {parent}을(를) 관리하는 곳에서 그 서비스의 MX 레코드를 지우세요.",
  "mailDomains.otherRecord":
    "아래 목록에 없는 레코드 때문에 {domain}을(를) 연결하지 못했습니다. {parent}을(를) 관리하는 곳에서 아래 레코드와 부딪히는 것을 지우세요.",
  "mailDomains.connectedText":
    "연결되었습니다. 봇이 {domain} 주소를 쓸 수 있습니다.",
  "mailDomains.sendsOnly":
    "연결되었습니다. 봇이 {domain}에서 메일을 보낼 수 있습니다.",
  "mailDomains.deafMissing":
    "봇이 메일을 받을 수 없습니다. {parent}을(를) 관리하는 곳에 MX 레코드가 없습니다.",
  "mailDomains.deafWrong":
    "봇이 메일을 받을 수 없습니다. {parent}을(를) 관리하는 곳의 MX 레코드가 틀렸습니다.",
  "mailDomains.doubted":
    "지난 확인에서 찾지 못한 레코드가 있습니다. 몇 분 뒤 다시 확인할 때까지 봇이 보내는 메일은 기다립니다.",
  "mailDomains.stoppedUnread":
    "메일이 멈췄습니다. {domain}의 레코드를 찾지 못했습니다.",
  "mailDomains.stoppedMissingOne":
    "메일이 멈췄습니다. {parent}을(를) 관리하는 곳에 레코드 1개가 없습니다.",
  "mailDomains.stoppedMissing":
    "메일이 멈췄습니다. {parent}을(를) 관리하는 곳에 레코드 {count}개가 없습니다.",
  "mailDomains.stoppedWrongOne":
    "메일이 멈췄습니다. {parent}을(를) 관리하는 곳의 레코드 1개가 틀렸습니다.",
  "mailDomains.stoppedWrong":
    "메일이 멈췄습니다. {parent}을(를) 관리하는 곳의 레코드 {count}개가 틀렸습니다.",
  "mailDomains.stoppedBoth":
    "메일이 멈췄습니다. {parent}을(를) 관리하는 곳의 레코드 {count}개가 없거나 틀렸습니다.",
  "mailDomains.endedText":
    "이 도메인은 이제 연결되어 있지 않습니다. 봇이 받은 메일은 남습니다. 다시 쓰려면 다시 연결하세요.",
  "mailDomains.unknownText": "이 도메인은 지금 작동하지 않습니다.",
  "mailDomains.ends": "레코드를 못 찾으면 연결이 끝나는 때",
  "mailDomains.looked": "마지막 확인",
  "mailDomains.records": "{domain}의 레코드",
  "mailDomains.recordsTitle": "레코드",
  "mailDomains.column.type": "종류",
  "mailDomains.column.name": "이름",
  "mailDomains.column.value": "값",
  "mailDomains.column.status": "상태",
  "mailDomains.priority": "우선순위 {priority}",
  "mailDomains.for.proof": "{org}이(가) 도메인의 주인임을 보입니다",
  "mailDomains.for.receiving": "봇이 메일을 받게 합니다",
  "mailDomains.for.sending": "봇이 보낸 메일이 스팸으로 가지 않게 합니다",
  "mailDomains.nameOf": "이름 {name}",
  "mailDomains.valueOf": "{name}의 값",
  "mailDomains.found.right": "맞음",
  "mailDomains.found.wrong": "값이 틀림",
  "mailDomains.found.absent": "아직 못 찾음",
  "mailDomains.found.unchecked": "아직 확인 안 함",
  "mailDomains.seen":
    "찾은 값은 {seen}입니다. 위의 값으로 바꾸세요. 둘 다 있으면 예전 것을 지우세요.",
  "mailDomains.unseen": "위의 값으로 바꾸세요.",
  "mailDomains.copyAll": "모두 복사",
  "mailDomains.copyHead":
    "{parent}을(를) 관리하는 곳에 이 레코드들을 추가하세요.",
  "mailDomains.copied": "복사됨",
  "mailDomains.copyFailed": "복사하지 못했습니다. 한 줄씩 복사하세요.",
  "mailDomains.check": "지금 확인",
  "mailDomains.checking": "확인하는 중…",
  "mailDomains.checkedJustNow": "방금 확인했습니다. 1분 뒤에 다시 해 보세요.",
  "mailDomains.actions": "{domain} 더 보기",
  "mailDomains.remove": "도메인 빼기",
  "mailDomains.removing": "빼는 중…",
  "mailDomains.removeTitle": "{domain}을(를) 뺄까요?",
  "mailDomains.removeBots": "이 봇들은 {domain} 주소를 더는 쓸 수 없습니다.",
  "mailDomains.removeMore": "외 {count}개",
  "mailDomains.removeNone": "{domain} 주소를 쓰는 봇은 없습니다.",
  "mailDomains.removeUnread":
    "{domain} 주소를 쓰는 봇은 그 주소를 더는 쓸 수 없습니다.",
  "mailDomains.removeKept": "이미 받은 메일은 남습니다.",
  "mailDomains.removeLost":
    "이 주소들로 오는 메일은 MX 레코드를 지울 때까지 사라집니다.",
};
