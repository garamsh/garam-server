// The words of an organization's Home screen, in
// Korean. Merged into `ko` in ko.ts.
import type { homeEn } from "./home.en";

export const homeKo: Record<keyof typeof homeEn, string> = {
  "home.subject": "이 조직",
  "home.today": "오늘",
  "home.today.todo": "내 할 일",
  "home.today.next": "다음 일정",
  "home.today.bots": "봇이 한 일",
  "home.today.subject": "오늘 내 일",
  "home.count.bot.one": "봇 1개",
  "home.count.bot.other": "봇 {count}개",
  "home.count.person.one": "사람 1명",
  "home.count.person.other": "사람 {count}명",
};
