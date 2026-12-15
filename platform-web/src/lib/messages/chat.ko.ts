// The words of an organization's Chat screen (ADR-0274), in Korean: a
// record of every English word, so one missing here fails the type
// check. The terms follow the desktop's Chat (`messages.chat.ko.ts`).
import type { chatEn } from "./chat.en";

export const chatKo: Record<keyof typeof chatEn, string> = {
  "chat.title": "채팅",
  "chat.pageTitle": "채팅 — garam",
  "chat.subject": "이 조직의 채팅",
  "chat.list": "채팅 목록",
  "chat.groups": "그룹",
  "chat.direct": "1:1 대화",
  "chat.new": "새 채팅",
  "chat.newTo": "대화 상대",
  "chat.nobody": "이 조직에는 아직 채팅할 봇이 없습니다.",
  "chat.empty": "아직 채팅이 없습니다. 새 채팅으로 시작하세요.",
  "chat.choose": "목록에서 채팅을 선택하세요.",
  "chat.noMessages": "아직 메시지가 없습니다.",
  "chat.group": "그룹",
  "chat.messageTo": "{name}에게 메시지",
  "chat.send": "보내기",
  "chat.sending": "보내는 중…",
  "chat.refused": "보내지 못했습니다. 작성한 내용을 확인하세요.",
  "chat.unread": "읽지 않음 {count}",
  "chat.messages": "메시지",
  "chat.you": "나",
  "chat.older": "이전 메시지",
  "chat.latest": "최신 메시지로",
  "chat.moreChats": "채팅 더 보기",
  "chat.dock": "채팅",
  "chat.search": "채팅 검색",
  "chat.searching": "나머지 채팅을 불러오는 중…",
  "chat.noMatch": "일치하는 채팅이 없습니다.",
  "chat.allChats": "모든 채팅",
  "chat.listUnavailable": "채팅을 불러오지 못했습니다.",
  "chat.moreFailed": "채팅을 더 불러오지 못했습니다.",
  "chat.closed": "{name} 님은 더 이상 없습니다. 이 채팅은 읽을 수만 있습니다.",
  "chat.botsOnly":
    "채팅은 봇과 합니다. 이 채팅은 읽을 수만 있습니다. 구성원에게는 메일로 쓰세요.",
};
