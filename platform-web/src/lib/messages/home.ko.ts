// The words of an organization's Home screen, in
// Korean. Merged into `ko` in ko.ts.
import type { homeEn } from "./home.en";

export const homeKo: Record<keyof typeof homeEn, string> = {
  "home.subject": "이 조직",
  "home.needs.title": "당신의 차례",
  "home.needs.empty": "기다리는 일이 없습니다.",
  "home.start.lead": "여기서 시작하세요",
  "home.groups.title": "내 그룹",
  "home.groups.subject": "내 그룹",
  "home.groups.refused": "이 조직의 그룹",
  "home.look.title": "살펴볼 것",
  "home.look.refused": "이 조직의 봇",
  "home.look.agent": "봇",
  "home.state.provisioningFailed": "준비 실패",
  "home.state.disconnected": "연결 끊김",
  "home.team.hidden": "구성원이 당신에게 보이지 않습니다.",
  "home.team.you": "나",
  "home.team.person": "사람",
  "home.team.agent": "봇",
  "home.team.unknown": "알 수 없음",
};
