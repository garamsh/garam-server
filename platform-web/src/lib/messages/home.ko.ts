// The words of an organization's Home screen, in
// Korean. Merged into `ko` in ko.ts.
import type { homeEn } from "./home.en";

export const homeKo: Record<keyof typeof homeEn, string> = {
  "home.subject": "이 조직",
  "home.start.lead": "여기서 시작하세요",
  "home.bots.title": "봇",
  "home.bots.all": "전체",
  "home.count.bot.one": "봇 1개",
  "home.count.bot.other": "봇 {count}개",
  "home.count.person.one": "사람 1명",
  "home.count.person.other": "사람 {count}명",
  "home.groups.title": "내 그룹",
  "home.groups.subject": "내 그룹",
  "home.groups.refused": "이 조직의 그룹",
  "home.look.refused": "이 조직의 봇",
  "home.team.hidden": "구성원이 당신에게 보이지 않습니다.",
  "home.team.you": "나",
  "home.team.person": "사람",
  "home.team.agent": "봇",
  "home.team.unknown": "알 수 없음",
};
