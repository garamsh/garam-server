// An organization's app connections' words in Korean: a record of every
// English word, so one missing here fails the type check.
import type { connectionsEn } from "./connections.en";

export const connectionsKo: Record<keyof typeof connectionsEn, string> = {
  "connections.title": "커넥터",
  "connections.group": "서비스",
  "connections.list": "서비스",
  "connections.subject": "이 조직이 연결한 서비스",
  "connections.empty": "연결하거나 설치할 서비스가 아직 없습니다.",
  "connections.offered": "계정을 연결하면 봇이 사용합니다.",
  "connections.notConnected": "연결 안 됨",
  "connections.connectNamed": "{name} 연결",
  "connections.another": "다른 계정 연결",
  "connections.connected": "연결됨",
  "connections.reconnectNeeded": "다시 연결 필요",
  "connections.reconnectNeededHint":
    "서비스가 이 권한의 갱신을 거절했습니다. 누군가 다시 연결할 때까지 어떤 봇도 토큰을 받지 못합니다.",
  "connections.provider": "서비스",
  "connections.scopes": "범위",
  "connections.noScopes": "서비스의 기본값",
  "connections.connectedBy": "연결한 사람",
  "connections.connectedAt": "연결한 때",
  "connections.allowed": "토큰을 받는 봇",
  "connections.allowedAll": "조직의 모든 봇",
  "connections.allowedNone": "아직 없음",
  "connections.allowedSome": "고른 봇 {count}개",
  "connections.allowListTitle": "쓸 수 있는 봇",
  "connections.allowAll": "조직의 모든 봇",
  "connections.allowChosen": "여기서 고른 봇만",
  "connections.noBots": "조직에 고를 봇이 없습니다.",
  "connections.botsUnread":
    "garam이 조직의 봇을 읽지 못했습니다. 지금 고른 것은 그대로 둡니다.",
  "connections.saveAllowList": "저장",
  "connections.savingAllowList": "저장하는 중…",
  "connections.allowListSaved": "저장했습니다.",
  "connections.reconnect": "다시 연결",
  "connections.disconnect": "연결 끊기",
  "connections.disconnecting": "끊는 중…",
  "connections.disconnectLabel": "{name} 연결 끊기",
  "connections.reconnectLabel": "{name} 다시 연결",
  "connections.name": "이름",
  "connections.nameHint":
    "봇과 이 페이지가 연결을 부르는 이름입니다. 영문 소문자, 숫자, 하이픈만 씁니다. 같은 서비스를 같은 이름으로 연결하면 다시 연결됩니다.",
  "connections.connect": "연결",
  "connections.connecting": "서비스를 여는 중…",
  "connections.invalid":
    "이름은 영문 소문자, 숫자, 하이픈으로 적고 서비스를 고르세요.",
  "connections.result.connected": "{name}을(를) 연결했습니다.",
  "connections.result.connectedHint":
    "쓸 수 있는 봇을 고르기 전에는 어떤 봇도 토큰을 받지 못합니다.",
  "connections.result.denied": "{name}을(를) 연결하지 않았습니다.",
  "connections.result.deniedHint":
    "서비스에서 동의를 거절해서 아무것도 남기지 않았습니다.",
  "connections.result.failed": "{name}을(를) 연결하지 못했습니다.",
  "connections.result.failedHint":
    "서비스의 응답을 마무리하지 못했거나 요청 시간이 지났습니다. 다시 시작하세요.",
  "connections.personOnly": "자동화는 쓸 수 없습니다.",
  "connections.everyScope":
    "{name}에서는 봇이 무엇을 쓰든, 본인이 그곳에서 할 수 있는 모든 일의 권한을 요청합니다. 이후 garam이 이 연결의 목록에 따라 도구마다 제한합니다.",
  "connections.chosenThere":
    "권한은 {name} 화면에서 고르며, 그 선택은 그곳을 쓰는 회사 전체에 적용됩니다.",
  "connections.bot.unread":
    "이 봇의 커넥터를 읽지 못했습니다. 다시 시도해 주세요.",
  "connections.bot.none": "이 봇에는 커넥터가 없습니다.",
  "connections.bot.noneAllowed":
    "이 봇이 쓸 수 있는 연결이 없습니다. 커넥터에서 연결마다 쓸 봇을 골라 주세요.",
  "connections.bot.add": "추가",
  "connections.bot.allow": "항상 허용",
  "connections.bot.allowHint": "묻지 않고 씁니다",
  "connections.bot.ask": "항상 물어보기",
  "connections.bot.askHint": "보내거나 바꿀 때마다 받은 편지함으로 묻습니다",
  "connections.bot.valueOf": "{name}에서 물을지",
  "connections.bot.removeNamed": "{name} 빼기",
  "connections.bot.reconnect": "커넥터에서 다시 연결해야 합니다",
  "connections.bot.open": "커넥터 열기",
  "connections.bot.blocked": "조직이 차단했습니다",
  "connections.bot.unusable": "쓸 수 없습니다",
  "connections.bot.sameService": "이 서비스는 이미 다른 방식으로 주었습니다",
  "connections.bot.shell":
    "봇이 셸에서 바로 씁니다. 쓰기 전에 물을 수 없습니다.",
  "connections.bot.noAsk": "봇이 쓰기 전에 물을 수 없습니다.",
  "connections.bot.asksGoTo": "물음을 받을 사람",
  "connections.bot.nobody": "없음",
  "connections.bot.unanswered":
    "받을 사람이 없어, 물어야 하는 일은 거절됩니다.",
  "connections.bot.earlierMail": "{name} 님이 이 봇의 지난 메일도 읽게 됩니다.",
  "connections.bot.change": "변경",
  "connections.signIn": "새 탭에서 {name}에 로그인하고 허용해 주세요.",
  "connections.waiting": "{name}을(를) 기다리는 중",
  "connections.openAgain": "{name} 다시 열기",
  "connections.ended.denied": "{name}에서 허용하지 않아 연결하지 못했습니다.",
  "connections.ended.failed":
    "{name}을(를) 연결하지 못했습니다. 다시 해 주세요.",
  "connections.close": "닫기",
  "connections.tryAgain": "다시 하기",
  "connections.result.slack_workspace_taken":
    "다른 조직이 이미 연결한 Slack 워크스페이스입니다. 워크스페이스 관리자가 Slack에서 가람을 제거하면 여기에서 연결할 수 있습니다.",
  "connections.result.slack_other_workspace":
    "지금 연결되어 있는 워크스페이스가 아닙니다. 다른 워크스페이스를 연결하려면 먼저 연결을 끊어 주세요.",
  "connections.result.slack_enterprise":
    "Slack Enterprise 조직 전체에 설치되었습니다. 가람은 워크스페이스 하나만 받습니다. 워크스페이스 하나에 설치해서 다시 연결해 주세요.",
};
