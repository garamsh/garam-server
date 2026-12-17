// The words of the screens where an organization asks a member to
// create a bot for it (ADR-0257), in Korean: a record of every English
// word, so one missing here fails the type check.
import type { botRequestsEn } from "./bot-requests.en";

export const botRequestsKo: Record<keyof typeof botRequestsEn, string> = {
  "botRequests.title": "구성원에게 요청한 봇",
  "botRequests.description":
    "이 조직이 구성원에게 만들어 달라고 요청한 봇입니다. 이렇게 만든 봇은 조직의 것이며, 구성원이 떠나도 남습니다.",
  "botRequests.pageTitle": "구성원에게 요청한 봇 — garam",
  "botRequests.open": "답을 기다리는 요청",
  "botRequests.answered": "답을 받은 요청",
  "botRequests.noneOpen": "답을 기다리는 요청이 없습니다.",
  "botRequests.noneAnswered": "답을 받은 요청이 없습니다.",
  "botRequests.colName": "봇",
  "botRequests.colPerson": "요청받은 사람",
  "botRequests.colBy": "요청한 사람",
  "botRequests.colState": "상태",
  "botRequests.colOwner": "소유",
  "botRequests.colAnswered": "답한 때",
  "botRequests.state.asked": "대기 중",
  "botRequests.state.accepted": "수락됨",
  "botRequests.state.refused": "거절됨",
  "botRequests.state.withdrawn": "철회됨",
  "botRequests.state.lapsed": "만료됨",
  "botRequests.ownedBy.organization": "이 조직",
  "botRequests.soulShown": "SOUL 보기",
  "botRequests.bot": "{bot}(으)로 만들어짐",
  "botRequests.link": "구성원에게 요청한 봇",
  "botRequests.back": "등록된 봇",
  "botRequests.ask": "구성원에게 봇 만들기 요청",
  "botRequests.askTitle": "구성원에게 봇 만들기 요청",
  "botRequests.askBody":
    "구성원이 아래 SOUL을 읽고 수락하거나 거절합니다. 수락하면 봇이 만들어지고 이 조직의 것이 됩니다. 보낸 SOUL은 바꿀 수 없으니, 바꾸려면 요청을 철회하고 다시 요청하세요.",
  "botRequests.askMember": "구성원",
  "botRequests.askName": "봇 이름",
  "botRequests.askSoul": "SOUL(봇이 시작할 지침)",
  "botRequests.askConfirm": "요청 보내기",
  "botRequests.askPending": "보내는 중…",
  "botRequests.askDismiss": "보내지 않음",
  "botRequests.askRefused": "구성원을 고르고, 봇 이름과 SOUL을 적어 주세요.",
  "botRequests.askNoMembers": "구성원을 읽지 못해 지금은 요청할 수 없습니다.",
  "botRequests.withdraw": "철회",
  "botRequests.withdrawTitle": "이 요청을 철회할까요?",
  "botRequests.withdrawBody":
    "구성원이 더는 수락할 수 없습니다. 봇은 만들어지지 않습니다.",
  "botRequests.withdrawPending": "철회하는 중…",
  "botRequests.withdrawDismiss": "그대로 두기",
  "botRequests.withdrawRefused": "철회할 요청을 알려 주세요.",
  "botRequests.readRefused":
    "이 조직이 구성원에게 요청한 봇을 볼 권한이 없습니다.",
  "botRequests.unreachable":
    "garam이 응답하지 않아 요청을 보여 드리지 못합니다.",
  "botRequests.hostedBy": "{name}의 PC (요청을 받아들임)",
  "botRequests.hostIsolation.isolated": "격리됨",
  "botRequests.hostIsolation.on_this_pc": "격리 없음: PC의 파일에 닿음",
  "botRequests.hostIsolation.unknown": "격리 상태 알림 없음",
};
