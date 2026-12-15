// The registered-bot screens' words in Korean: a record of every English
// word, so one missing here fails the type check.
import type { registeredBotsEn } from "./registered-bots.en";

export const registeredBotsKo: Record<keyof typeof registeredBotsEn, string> = {
  "registeredBots.title": "등록된 봇",
  "registeredBots.description":
    "구성원이 이 조직에 제공한 개인 봇입니다. 봇의 SOUL만 넘어가며, 봇이 어디서 실행되는지를 이유로 막지 않습니다.",
  "registeredBots.active": "등록됨",
  "registeredBots.requests": "요청과 초대",
  "registeredBots.none": "이 조직에 등록된 봇이 없습니다.",
  "registeredBots.noneOpen": "열려 있는 요청이나 초대가 없습니다.",
  "registeredBots.colName": "봇",
  "registeredBots.colOwner": "소유자",
  "registeredBots.colState": "상태",
  "registeredBots.colPlace": "실행 위치",
  "registeredBots.colIsolation": "격리",
  "registeredBots.colChanged": "위치 변경",
  "registeredBots.review": "검토",
  "registeredBots.state.requested": "요청됨",
  "registeredBots.state.invited": "초대함",
  "registeredBots.state.active": "활성",
  "registeredBots.state.ended": "종료됨",
  "registeredBots.runsOn.member_pc": "구성원의 PC",
  "registeredBots.runsOn.cluster": "클러스터",
  "registeredBots.runsOn.unset": "아직 알 수 없음",
  "registeredBots.isolation.isolated": "격리됨",
  "registeredBots.isolation.on_this_pc": "이 PC에서 그대로 실행",
  "registeredBots.isolation.unset": "아직 알 수 없음",
  "registeredBots.notice.member_pc":
    "구성원의 PC에서 실행됩니다. PC 소유자와 그의 개인 봇이 열 수 있습니다.",
  "registeredBots.notice.cluster":
    "클러스터에서 실행됩니다. 조직의 관리자만 들어갈 수 있습니다.",
  "registeredBots.placeChanged": "수락한 뒤 실행 위치가 바뀌었습니다:",
  "registeredBots.invite": "구성원의 봇 초대",
  "registeredBots.inviteTitle": "구성원에게 봇 등록을 초대합니다",
  "registeredBots.inviteBody":
    "구성원이 봇의 SOUL을 붙여 답하면, 관리자가 읽은 뒤에 수락합니다.",
  "registeredBots.inviteMember": "구성원",
  "registeredBots.inviteName": "봇 이름",
  "registeredBots.inviteConfirm": "초대 보내기",
  "registeredBots.invitePending": "보내는 중…",
  "registeredBots.inviteDismiss": "취소",
  "registeredBots.inviteRefused": "구성원을 고르고 봇 이름을 입력하세요.",
  "registeredBots.approveRefused": "봇과 읽은 SOUL을 지정하세요.",
  "registeredBots.endRefused": "종료할 등록을 지정하세요.",
  "registeredBots.inviteNoMembers":
    "구성원을 읽지 못해 지금은 초대할 수 없습니다.",
  "registeredBots.pageTitle": "등록된 봇 — garam",
  "registeredBots.soul": "SOUL",
  "registeredBots.soulUnread": "이 SOUL은 보여 드릴 수 없습니다.",
  "registeredBots.soulVersion": "SOUL 버전",
  "registeredBots.accept": "봇 수락",
  "registeredBots.acceptTitle": "이 봇을 수락할까요?",
  "registeredBots.acceptBody":
    "여기서 읽은 SOUL 버전 {version}을 수락합니다. 그 전에 소유자가 고치면 수락은 거절됩니다.",
  "registeredBots.acceptPending": "수락하는 중…",
  "registeredBots.acceptDismiss": "나중에",
  "registeredBots.refuse": "봇 거절",
  "registeredBots.refuseTitle": "이 봇을 거절할까요?",
  "registeredBots.refuseBody":
    "요청이 끝납니다. 소유자는 봇을 다시 제공할 수 있습니다.",
  "registeredBots.refusePending": "거절하는 중…",
  "registeredBots.refuseDismiss": "그대로 두기",
  "registeredBots.end": "등록 종료",
  "registeredBots.endTitle": "이 등록을 종료할까요?",
  "registeredBots.endBody":
    "봇이 더는 등록된 상태가 아닙니다. 기록과 메일은 남습니다.",
  "registeredBots.endOwnBody":
    "봇이 조직에서 빠집니다. 봇과 그 기억은 내게 남고, 기록과 메일은 조직에 남습니다.",
  "registeredBots.endPending": "종료하는 중…",
  "registeredBots.endDismiss": "유지",
  "registeredBots.waitingOwner": "소유자가 초대에 답하기를 기다리는 중입니다.",
  "registeredBots.readRefused": "이 조직의 등록된 봇을 읽을 수 없습니다.",
  "registeredBots.unreachable":
    "garam이 응답하지 않아 봇을 보여 드릴 수 없습니다.",
  "registeredBots.noLonger": "이 등록은 없습니다.",
  "registeredBots.back": "등록된 봇",
};
