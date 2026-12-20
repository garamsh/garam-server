// The words of an organization's Home screen and its generated lede, in
// Korean. Merged into `ko` in ko.ts.
import type { homeEn } from "./home.en";

export const homeKo: Record<keyof typeof homeEn, string> = {
  "home.subject": "이 조직",
  "home.needs.title": "당신의 차례",
  "home.needs.empty": "당신에게 맡겨진 일과 요청받은 검토가 여기에 나타납니다.",
  "home.start.lead": "아직 기다리는 일이 없습니다. 여기서 시작하세요:",
  "home.groups.title": "내 그룹",
  "home.groups.subject": "내 그룹",
  "home.groups.refused": "이 조직의 그룹",
  "home.groups.none": "이 조직에서 속한 그룹이 없습니다.",
  "home.look.title": "살펴볼 것",
  "home.look.description":
    "이 조직에서 읽을 수 있는 것 중 문제가 있는 것입니다.",
  "home.look.refused": "이 조직의 봇",
  "home.look.none": "읽을 수 있는 것 중 문제가 있는 것이 없습니다.",
  "home.look.agent": "봇",
  "home.state.provisioningFailed": "준비 실패",
  "home.state.disconnected": "연결 끊김",
  "home.team.hidden": "구성원이 당신에게 보이지 않습니다.",
  "home.team.you": "나",
  "home.team.person": "사람",
  "home.team.agent": "봇",
  "home.team.unknown": "알 수 없음",
  "home.lede.nothing": "당신을 기다리는 일이 없습니다.",
  "home.lede.noGroup": "여기서 속한 그룹이 없습니다.",
  "home.lede.groups": "{names}에 속해 있습니다.",
  "home.lede.noFailing": "읽을 수 있는 것 중 문제가 있는 것이 없습니다.",
  "home.lede.oneFailing": "{names}을(를) 살펴보세요.",
  "home.lede.manyFailing": "살펴볼 것: {names}.",
  "home.lede.and": " 및 ",
  "home.lede.more": "{count}개 더",
};
