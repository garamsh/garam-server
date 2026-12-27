// The words of the projects screens, in Korean. Merged into `ko` in
// ko.ts.
import type { projectsEn } from "./projects.en";

export const projectsKo: Record<keyof typeof projectsEn, string> = {
  "projects.title": "프로젝트",
  "projects.subject": "이 조직의 프로젝트",
  "projects.empty": "아직 프로젝트가 없습니다.",
  "projects.create": "프로젝트 만들기",
  "projects.create.title": "프로젝트 만들기",
  "projects.create.description":
    "에이전트는 프로젝트 안에서 만들어지며, 주소에 만들어진 프로젝트의 이름이 들어갑니다.",
  "projects.create.created": "{name}을(를) 만들었습니다.",
  "projects.field.name": "프로젝트 이름",
  "projects.create.placeholder": "프런트엔드",
  "projects.create.creating": "만드는 중…",
  "projects.page.pageTitle": "프로젝트 — garam",
  "projects.page.title": "프로젝트",
  "projects.page.description": "이 조직의 프로젝트입니다.",
  "projects.page.subject": "이 프로젝트",
  "projects.page.idLabel": "프로젝트 식별자",
  "projects.page.nameNote": "이름만 바뀝니다.",
  "projects.delete": "프로젝트 삭제",
  "projects.delete.consequence": "프로젝트와 그 소속을 영구히 없앱니다.",
  "projects.rename.saving": "저장하는 중…",
  "projects.rename.save": "이름 저장",
  "projects.rename.done": "{name}(으)로 바꿨습니다.",
  "projects.search": "프로젝트 찾기",
  "projects.noMatch": "맞는 프로젝트가 없습니다",
  "projects.col.name": "이름",
  "projects.col.members": "구성원과 팀",
  "projects.col.people": "사람",
  "projects.col.bots": "봇",
  "projects.people": "{count}명",
  "projects.bots": "{count}개",
  "projects.none": "없음",
  "projects.unread": "읽지 못했습니다",
};
