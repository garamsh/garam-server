// The console shell's words in Korean: a record of every English word.
import type { consoleEn } from "./console.en";

export const consoleKo: Record<keyof typeof consoleEn, string> = {
  "locale.label": "언어",
  "locale.en": "English",
  "locale.ko": "한국어",

  // The console's error boundary (error.tsx).
  "console.error.title": "이 페이지를 불러오지 못했습니다",
  "console.error.body":
    "페이지를 불러오는 동안 저희 쪽에서 문제가 생겼습니다. 다시 시도하고, 계속 같은 일이 생기면 아래 참조 값을 관리자에게 알려 주세요.",
  "console.error.reference": "참조 값",
  "console.loading": "불러오는 중",

  // The CLI sign-in page (device/page.tsx).
  "console.device.pageTitle": "CLI에서 로그인 — garam",
  "console.device.body": "승인하면 CLI가 {who} 님으로 동작하게 됩니다.",
  "console.device.you": "사용자",

  // The sessions page (sessions/page.tsx).
  "console.sessions.pageTitle": "세션 — garam",
  "console.sessions.subject": "내 세션",

  // The "Your access" panel (your-access.tsx, access-reading.ts).
  "console.access.title": "내 접근 권한",
  "console.access.everything": "모든 것을 할 수 있습니다.",
  "console.access.cannot": "{what} 할 수 없습니다.",
  "console.access.details": "세부 정보",
  "console.access.allowed": "허용됨",
  "console.access.denied": "허용되지 않음",
  "console.access.unknown": "실행할 때 결정됩니다",
  "console.access.missing": "없는 권한: ",
  "console.access.deniedBy": "차단한 주체: ",
  "console.access.holdersForbidden": "보유자를 보여줄 수 없습니다.",
  "console.access.noneFirstFifty": "처음 50명 중 아무도 보유하지 않았습니다.",
  "console.access.none": "아무도 보유하지 않았습니다.",
  "console.access.whoCan": "보유자:",
  "console.access.andMore": "더 있음",
  "console.access.unnamed": "이름이 없는 구성원",
  "console.access.orgRole": "내 조직의 역할 {role}",
  "console.access.projectRole": "프로젝트 {name}의 역할 {role}",
  "console.access.groupRole": "그룹 {name}의 역할 {role}",
  "console.access.roleLink": "역할 {role} 링크",
  "console.access.guardrail": "가드레일 {policy}",
  "console.access.permit": "허용 규칙 {policy}",
  "console.access.systemPolicy": "시스템 정책 {policy}",
  "console.access.policy": "정책 {policy}",
  "console.access.policyOther": "다른 조직의 정책",
  "console.access.evaluateFailed": "정책 {policy}을(를) 평가하지 못했습니다",
  "console.access.evaluateFailedNamed":
    "정책 {policy}을(를) 평가하지 못했습니다: {error}",
  "console.access.refused": "요청이 거부되었습니다",
  "console.access.refusedNamed": "요청이 거부되었습니다: {error}",

  // Membership (membership/): the add form, the table and the dialog.
  "console.membership.addTitle": "구성원 추가",
  "console.membership.groupMembers": "구성원",
  "console.membership.groupAgents": "에이전트",
  "console.membership.memberOrAgent": "구성원 또는 에이전트",
  "console.membership.chooseWho": "추가할 대상 선택",
  "console.membership.adding": "추가하는 중…",
  "console.membership.addTo": "{noun}에 추가",
  "console.membership.added": "{name} 님을 추가했습니다.",
  "console.membership.unlistedNote":
    "이 조직의 {names}은(는) 사용자에게 표시되지 않아 여기서 선택할 수 없습니다.",
  "console.membership.noneOutside":
    "표시할 수 있는 대상 중 이 {noun} 밖에 없는 사람이 없습니다.",
  "console.membership.allIn":
    "이 조직의 모든 구성원과 에이전트가 이미 이 {noun}에 있습니다.",
  "console.membership.owner": "소유자: {owner}",
  "console.membership.columnMember": "구성원",
  "console.membership.columnType": "유형",
  "console.membership.columnStatus": "상태",
  "console.membership.missing": "이 조직에서 찾을 수 없음",
  "console.membership.notChecked": "확인하지 않음",
  "console.membership.listedRefused":
    "이 조직의 {listed}은(는) 사용자에게 표시되지 않습니다",
  "console.membership.listed": "이 조직에 있음",
  "console.membership.columnActions": "작업",
  "console.membership.tableLabel": "{name}의 구성원",
  "console.membership.searchPlaceholder": "구성원 검색",
  "console.membership.emptyTitle": "구성원 없음",
  "console.membership.typeGroup": "그룹",
  "console.membership.typeMember": "구성원",
  "console.membership.typeAgent": "에이전트",
  "console.membership.typeUnknown": "알 수 없음",
  "console.membership.unlistedMembers": "구성원",
  "console.membership.unlistedAgents": "에이전트",
  "console.membership.unlistedRegisteredBots": "등록된 봇",
  "console.membership.remove": "제거",
  "console.membership.removeAria": "{name}에서 {label} 제거",
  "console.membership.removeTitle": "{name}에서 {label}을(를) 제거할까요?",
  "console.membership.removeBody":
    "이 {noun}의 소속만 제거됩니다. 조직이나 다른 {plural}에는 다른 변경이 없습니다.",
  "console.membership.removeConfirm": "{noun}에서 제거",
  "console.membership.removing": "제거하는 중…",

  // The scope nouns the membership sentences name.
  "console.membership.noun.group": "그룹",
  "console.membership.noun.project": "프로젝트",
  "console.membership.plural.groups": "그룹",
  "console.membership.plural.projects": "프로젝트",
};
