// The words of an organization's Chat screen (ADR-0274), in Korean: a
// record of every English word, so one missing here fails the type
// check. The terms follow the desktop's Chat (`messages.chat.ko.ts`).
import type { chatEn } from "./chat.en";

export const chatKo: Record<keyof typeof chatEn, string> = {
  "chat.title": "채팅",
  "chat.pageTitle": "채팅 — garam",
  "chat.subject": "이 조직의 채팅",
  "chat.list": "채팅 목록",
  "chat.new": "새 채팅",
  "chat.newTo": "대화 상대",
  "chat.nobody": "아직 대화할 봇이 없습니다.",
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
  "chat.older": "이전 메시지 보기",
  "chat.latest": "최신 메시지로",
  "chat.moreChats": "채팅 더 보기",
  "chat.listUnavailable": "채팅을 읽지 못했습니다.",
  "chat.moreFailed": "채팅을 더 읽지 못했습니다.",
  "chat.lost": "연결되지 않음",
  "chat.today": "오늘",
  "chat.yesterday": "어제",
  "chat.back": "채팅 목록으로",
  "chat.answering": "{name}의 답을 기다리는 중",
  "chat.noAnswer": "아직 답이 없습니다.",
  "chat.noneCame": "답을 받지 못했습니다.",
  "chat.noModel": "모델이 정해지지 않았습니다.",
  "chat.botState": "봇의 상태: {state}",
  "chat.sendAgain": "다시 보내기",
  "chat.botSettings": "봇 설정",
  "chat.readOnly": "이 채팅은 읽을 수만 있습니다.",
  "chat.closed": "{name} 봇이 더 이상 없습니다. 이 채팅은 읽을 수만 있습니다.",
  "chat.botsOnly":
    "채팅은 봇과 합니다. 이 채팅은 읽을 수만 있습니다. 구성원에게는 메일로 쓰세요.",
};
