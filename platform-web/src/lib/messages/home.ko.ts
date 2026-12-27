// The words of an organization's Home screen, in
// Korean. Merged into `ko` in ko.ts.
import type { homeEn } from "./home.en";

export const homeKo: Record<keyof typeof homeEn, string> = {
  "home.subject": "이 조직",
  "home.answer": "답하기",
  "home.turn": "내 차례",
  "home.turn.link": "받은 편지함",
  "home.turn.subject": "내 차례",
  "home.turn.givenBy": "{name}이(가) 맡김",
  "home.turn.dueToday": "오늘까지",
  "home.turn.dueOn": "{day}까지",
  "home.turn.todayAt": "오늘 {time}",
  "home.turn.allDay": "오늘 종일",
  "home.turn.two": "{a}과(와) {b}",
  "home.said": "봇이 한 일",
  "home.said.link": "채팅",
  "home.said.subject": "봇이 한 일",
  "home.documents": "최근 문서",
  "home.documents.link": "Cowork",
  "home.documents.subject": "최근 문서",
  "home.documents.untitled": "제목 없음",
  "home.documents.editedBy": "{name}이(가) 고침",
  "home.documents.uploadedBy": "{name}이(가) 올림",
  "home.count.bot.one": "봇 1",
  "home.count.bot.other": "봇 {count}",
  "home.count.person.one": "사람 1",
  "home.count.person.other": "사람 {count}",
};
