// The shared components' and the console shell's words, in Korean.
// Merged into `ko` in ko.ts.
export const sharedKo = {
  "shared.copied": "복사했습니다",
  "shared.copyFailed": "복사하지 못했습니다. 글자를 직접 선택해 복사하세요",
  "shared.copyLabel": "{label} 복사",
  "shared.copyIdentifier": "식별자 복사",
  "shared.copyIdentifierOf": "{label}의 식별자 복사: {value}",
  "shared.copyBlocked":
    "복사하지 못했습니다. 이 브라우저가 클립보드를 막았습니다.",
  "shared.diffNone": "바뀐 곳 없음",
  "shared.diffCounts": " ({added}줄 추가, {removed}줄 삭제)",
  "shared.diffAdded": "추가: ",
  "shared.diffRemoved": "삭제: ",
  "shared.diffRegion": "{before}에서 {after}까지의 줄",
  "shared.copy": "복사",
  "shared.download": "내려받기",
  "shared.downloaded": "내려받았습니다",
  "shared.downloadFailed": "내려받지 못했습니다. 대신 복사하세요.",
  "shared.copyFailedManual":
    "복사하지 못했습니다. 글자를 직접 선택해 복사하세요.",
  "shared.done": "완료",
  "shared.cancel": "취소",
  "shared.selected": "{count}개 선택됨",
  "shared.selectAll": "보이는 행 모두 선택",
  "shared.noMatch": "“{query}”와(과) 일치하는 항목이 없습니다.",
  "shared.pages": "{label} 페이지",
  "shared.range": "{total}개 중 {first}–{last}",
  "shared.previous": "이전",
  "shared.next": "다음",
  "shared.typeToConfirm": "확인하려면 {phrase}을(를) 입력하세요",
  "shared.unsent":
    "garam이 응답하지 않아 저장되었는지 알 수 없습니다. 다시 시도하기 전에 확인하세요.",
  "shared.cannotView": "{subject}을(를) 볼 수 없습니다",
  "shared.apiUnreachableTitle": "API에 연결할 수 없습니다",
  "shared.apiUnreachableBody":
    "garam이 응답할 때까지 이 페이지에서 {subject}을(를) 표시할 수 없습니다. 잠시 후 다시 시도하세요.",
  "shared.notFoundTitle": "페이지를 찾을 수 없습니다",
  "shared.notFoundBody":
    "이 페이지가 없거나 볼 권한이 없습니다. 주소를 확인하거나 내 조직에서 다시 시작하세요.",
  "shared.yourOrganizations": "내 조직",
  "shared.role.owner": "소유자",
  "shared.role.admin": "관리자",
  "shared.role.member": "구성원",
  "shared.hideSidebar": "사이드바 숨기기",
  "shared.showSidebar": "사이드바 보이기",
  "shared.star": "{name} 즐겨찾기에 추가",
  "shared.controlBlockedTitle": "여기서는 제어 서비스를 사용할 수 없습니다",
  "shared.openPlaces": "장소 열기",
  "shared.openCluster": "클러스터 열기",
  "shared.storedAck": "{noun}을(를) 보관했습니다. 다시 표시되지 않습니다.",
  "shared.starUnread":
    "세션을 읽지 못했습니다. 이 봇을 즐겨찾기에 추가하려면 새로고침하세요.",
  "shared.unsentInstance":
    "garam이 응답하지 않아 인스턴스가 만들어졌는지 알 수 없습니다. 다시 시도하기 전에 인스턴스 목록을 확인하세요.",
  "shared.unsentApp":
    "garam이 응답하지 않아 앱이 설치되었는지 알 수 없습니다. 다시 시도하기 전에 앱 목록을 확인하세요.",
  "shared.unsentOperator":
    "garam이 응답하지 않아 운영자가 등록되었는지 알 수 없습니다. 다시 시도하기 전에 운영자 목록을 확인하세요.",
  "shared.makeRole": "{role}(으)로 변경",
  "shared.makeRoleTitle": "{name}님을 {role}(으)로 변경할까요?",
  "shared.makeRolePending": "변경하는 중…",
  "shared.roleEffect.owner":
    "소유자는 조직과 다른 소유자를 관리하고 조직을 삭제할 수 있습니다.",
  "shared.roleEffect.admin": "관리자는 구성원, 팀, 프로젝트를 관리합니다.",
  "shared.roleEffect.member": "구성원은 조직이 공유한 것을 사용합니다.",
  "shared.admitsAs": "구성원 한 명을 {role}(으)로 한 번 들어오게 합니다.",
  "shared.somethingWrong": "문제가 생겼습니다",
  "shared.tryAgain": "다시 시도",
} as const;
