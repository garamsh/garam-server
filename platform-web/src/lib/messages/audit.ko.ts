// The words of a refused audit read, the sessions list and the CLI sign-in
// form, in Korean. Merged into `ko` in ko.ts.
import type { auditEn } from "./audit.en";

export const auditKo: Record<keyof typeof auditEn, string> = {
  "sessions.browser": "브라우저",
  "sessions.cli": "터미널",
  "sessions.cliOn": "{name}의 터미널",
  "sessions.signedInOn": "{date} 로그인",
  "sessions.revokeTitle": "{name}에서 로그아웃할까요?",
  "sessions.revokeHere": "여기서 로그아웃됩니다.",
  "sessions.revokeElsewhere": "다음 요청부터 더는 쓸 수 없습니다.",
  "device.signedInTitle": "CLI에 로그인했습니다",
  "device.signedInBody": "터미널로 돌아가세요.",
  "device.deniedTitle": "로그인을 거부했습니다",
  "device.deniedBody": "터미널에서 다시 시도할 수 있습니다.",
  "device.goToOrgs": "내 조직으로 가기",
  "device.code": "코드",
  "device.saving": "저장하는 중…",
  "device.approve": "승인",
  "device.deny": "거부",
  "audit.sideRefused": "{subject}을(를) 볼 수 없습니다.",
};
