// The words of the command palette and of the section names in Korean: a
// record of every English word.
import type { navigationEn } from "./navigation.en";

export const navigationKo: Record<keyof typeof navigationEn, string> = {
  "nav.newOrganization": "새 조직",
  "nav.home": "홈",
  "nav.projects": "프로젝트",
  "nav.bots": "봇",
  "nav.registeredBots": "등록된 봇",
  "nav.members": "구성원",
  "nav.products": "제품",
  "nav.groups": "그룹과 리드",
  "nav.settings": "설정",
  "nav.places": "실행 위치",
  "nav.apps": "앱",
  "nav.permissions": "권한",
  "nav.appAccess": "앱 접근",
  "nav.audit": "접근 기록",
  "palette.title.actions": "이 페이지의 작업",
  "palette.title.search": "검색 또는 이동",
  "palette.description.actions":
    "여기서 할 일을 고르세요. 각 항목에 이어지는 일이 적혀 있습니다.",
  "palette.description.search":
    "구성원, 봇, 그룹, 프로젝트를 찾고, 메뉴로 이동하고, 이 페이지에서 작업하고, 조직을 바꾸고, 테마를 바꿉니다.",
  "palette.placeholder.actions": "이 페이지의 작업…",
  "palette.placeholder.search": "구성원, 봇, 그룹 찾기…",
  "palette.empty.noActions": "이 페이지에는 작업이 없습니다.",
  "palette.empty.searching": "검색하는 중…",
  "palette.empty.nothing": "일치하는 항목이 없습니다.",
  "palette.group.actions": "이 페이지의 작업",
  "palette.group.goTo": "이동",
  "palette.group.organizations": "조직",
  "palette.group.theme": "테마",
  "palette.more": "{kind}에서 {count}개 더…",
  "palette.unanswered": "garam이 검색에 응답하지 않았습니다.",
  "palette.theme.system": "시스템 테마 사용",
  "palette.theme.light": "라이트 테마 사용",
  "palette.theme.dark": "다크 테마 사용",
  "palette.hint.open": "열기",
  "palette.hint.move": "이동",
  "palette.hint.close": "닫기",
};
