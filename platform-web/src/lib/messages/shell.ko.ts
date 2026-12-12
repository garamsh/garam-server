// The console shell's rail and list column in Korean: a record of every
// English word.
import type { shellEn } from "./shell.en";

export const shellKo: Record<keyof typeof shellEn, string> = {
  "shell.main": "메인",
  "shell.spaces": "조직",
  "shell.addOrg": "조직 참여 또는 만들기",
  "shell.account": "내 계정",
  "shell.menu": "메뉴",
  "shell.back": "{name}, 메뉴로 돌아가기",
  "shell.settings": "앱 설정",
  "shell.theme": "테마",
  "shell.theme.system": "시스템",
  "shell.theme.light": "라이트",
  "shell.theme.dark": "다크",
  "shell.sessions": "세션",
  "shell.signOut": "로그아웃",
  "shell.menu.bots": "봇",
  "shell.menu.people": "사람",
  "shell.menu.admin": "관리",
  "shell.admin.members": "구성원",
  "shell.admin.groups": "그룹",
  "shell.admin.projects": "프로젝트",
  "shell.admin.permissions": "권한",
  "shell.admin.places": "실행 위치",
  "shell.admin.apps": "앱",
  "shell.admin.consents": "앱 접근",
  "shell.admin.audit": "접근 기록",
  "shell.admin.settings": "설정",
  "shell.bots.bots": "봇",
  "shell.bots.registered": "등록된 봇",
  "shell.bots.new": "새 봇",
};
