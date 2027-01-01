// The console shell's words in Korean: a record of every English word.
import type { consoleEn } from "./console.en";

export const consoleKo: Record<keyof typeof consoleEn, string> = {
  // The Teams screen's blocks (teams-home.tsx).
  "console.teamsHome.create": "팀 만들기",
  "console.teamsHome.find": "팀 찾기",
  "console.teamsHome.subteams": "하위 팀",
  "console.teamsHome.seats": "봇 자리",
  "console.teamsHome.seatCount": "{total} (빈자리 {open})",
  "console.teamsHome.empty": "구성원 없음",
  "console.teamsHome.none": "없음",

  // The console's error boundary (error.tsx).
  "console.error.title": "이 페이지를 불러오지 못했습니다",
  "console.error.body":
    "페이지를 불러오는 동안 저희 쪽에서 문제가 생겼습니다. 다시 시도하고, 계속 같은 일이 생기면 아래 참조 값을 관리자에게 알려 주세요.",
  "console.error.lost":
    "페이지를 불러오는 동안 인터넷 연결이 끊겼습니다. 연결이 돌아오면 저절로 다시 불러옵니다.",
  "console.error.reference": "참조 값",
  "console.loading": "불러오는 중",

  // The CLI sign-in page (device/page.tsx).
  "console.device.pageTitle": "CLI에서 로그인 — garam",
  "console.device.body": "승인하면 CLI가 {who} 님으로 동작하게 됩니다.",
  "console.device.you": "사용자",

  // The sessions page (sessions/page.tsx).
  "console.sessions.subject": "내 세션",

  // The password form on that page.
  "console.password.title": "비밀번호 변경",
  "console.password.current": "지금 비밀번호",
  "console.password.new": "새 비밀번호",
  "console.password.hint": "15자 이상. 다른 세션은 로그아웃됩니다.",
  "console.password.submit": "비밀번호 바꾸기",
  "console.password.changing": "바꾸는 중…",
  "console.password.changed": "비밀번호를 바꿨습니다.",
  "console.password.wrong": "지금 비밀번호가 틀렸습니다.",
  "console.password.length": "새 비밀번호는 15자 이상 128자 이하여야 합니다.",
  "console.password.none": "비밀번호가 없는 계정입니다.",
  "console.password.tooMany": "시도가 너무 많습니다. 잠시 뒤에 다시 하세요.",
  "console.ways.emailPassword": "이메일과 비밀번호",
  "console.ways.connect": "연결",
  "console.ways.disconnect": "연결 해제",
  "console.ways.addedOn": "{date} 연결",
  "console.ways.more": "더 보기",

  // Deleting the account, at the end of that page (garam ADR-0420).
  "console.deletion.button": "계정 삭제",
  "console.deletion.unavailable": "계정 삭제는 아직 준비 중입니다.",
  "console.deletion.line":
    "지금 모든 곳에서 로그아웃되고, 7일 뒤 계정이 영구히 삭제됩니다.",
  "console.deletion.account": "계정: {name}",
  "console.deletion.keep":
    "7일 안에 다시 로그인해 ‘계정 유지’를 누르면 계정이 유지됩니다.",
  "console.deletion.service": "연결한 서비스 {n}개의 연결이 지금 끊깁니다.",
  "console.deletion.services": "연결한 서비스 {n}개의 연결이 지금 끊깁니다.",
  "console.deletion.apple":
    "Apple 계정 설정의 ‘Apple로 로그인’에서 garam을 직접 지우세요.",
  "console.deletion.stays":
    "조직에 쓴 글은 내 이름 없이 남습니다. 조직에 등록한 봇의 이름과 지시문도 남습니다.",
  "console.deletion.pages":
    "조직에서 나만 보던 문서는 조직 소유자가 볼 수 있게 됩니다.",
  "console.deletion.pc":
    "PC에 있는 봇과 문서는 그대로 남습니다. 앱에서 직접 지우세요.",
  "console.deletion.pending": "삭제하는 중…",
  "console.deletion.first": "먼저 소유권을 넘기거나 삭제하세요:",
  "console.deletion.handOver": "소유권 넘기기",
  "console.deletion.handOverOrg": "{org} 소유권 넘기기",
  "console.deletion.deleteOrg": "삭제",
  "console.deletion.deleteOrgNamed": "{org} 삭제",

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
  "console.access.groupRole": "팀 {name}의 역할 {role}",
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
  "console.membership.typeGroup": "팀",
  "console.membership.typeMember": "사람",
  "console.membership.typeAgent": "봇",
  "console.membership.typeUnknown": "알 수 없음",
  "console.membership.unlistedMembers": "구성원",
  "console.membership.unlistedAgents": "에이전트",
  "console.membership.unlistedRegisteredBots": "등록된 봇",
  "console.membership.remove": "제거",
  "console.membership.removeAria": "{name}에서 {label} 제거",
  "console.membership.removeTitle": "{name}에서 {label}을(를) 제거할까요?",
  "console.membership.removeBody":
    "이 {noun}의 소속만 제거되며, 그 밖에는 바뀌지 않습니다.",
  "console.membership.removeConfirm": "{noun}에서 제거",
  "console.membership.removing": "제거하는 중…",

  // The scope nouns the membership sentences name.
  "console.membership.noun.group": "팀",
  "console.membership.noun.project": "프로젝트",
  "console.membership.plural.groups": "팀",
  "console.membership.plural.projects": "프로젝트",

  // The member list (_components/member-list.tsx): the people and the
  // agents tables, their filters and the add-to-a-group dialog.
  "console.memberList.columnName": "이름",
  "console.list.range": "{total}개 중 {from}–{to}",
  "console.list.previous": "이전 쪽",
  "console.list.next": "다음 쪽",
  "console.memberList.find": "구성원 찾기",
  "console.memberList.status": "상태",
  "console.memberList.anyStatus": "모든 상태",
  "console.memberList.active": "활성",
  "console.memberList.joined": "가입일",
  "console.memberList.teams": "팀",
  "console.memberList.noTeam": "없음",
  "console.memberList.makeRole": "{role}(으)로 바꾸기",
  "console.memberList.sentBy": "보낸 사람",
  "console.memberList.cancelInvitation": "초대 취소",
  "console.memberList.invitations": "초대",
  "console.memberList.columnStatus": "하는 일",
  "console.memberList.columnRunsOn": "실행 위치",
  "console.memberList.columnLastReport": "마지막 보고",
  "console.memberList.never": "없음",
  "console.memberList.actions": "동작",
  "console.memberList.actionsFor": "{name}에 대한 동작",
  "console.memberList.open": "열기",
  "console.memberList.addToGroupItem": "팀에 추가…",
  "console.memberList.countBots": "봇 {count}개",
  "console.memberList.chooseA": "{name} 선택",
  "console.memberList.aMember": "구성원",
  "console.memberList.noGroupToAdd": "추가할 수 있는 팀이 없습니다.",
  "console.memberList.addToGroup": "팀에 추가",
  "console.memberList.tableBots": "봇",
  "console.memberList.group": "팀",
  "console.memberList.search": "이름 또는 식별자로 필터",
  "console.memberList.select": "{name} 선택",
  "console.memberList.addToGroupTitle": "{who}을(를) 팀에 추가할까요?",
  "console.memberList.addToGroupBody": "팀에 주어진 권한을 함께 갖게 됩니다.",
  "console.memberList.addedOne": "구성원 1명을 추가했습니다.",
  "console.memberList.addedMany": "구성원 {count}명을 추가했습니다.",
  "console.memberList.any": "전체",

  // Agent health (_components/agent-status.ts): the two reported states
  // and the sentences derived from them (ADR-0053).
  "console.agentStatus.settingUp": "설정 중",
  "console.agentStatus.done": "완료",
  "console.agentStatus.failed": "실패",
  "console.agentStatus.noReportYet": "아직 보고 없음",
  "console.agentStatus.connected": "연결됨",
  "console.agentStatus.lost": "연결 끊김",
  "console.agentStatus.notChecked": "확인하지 않음",
  "console.agentStatus.nothingRuns": "지금 실행 중인 것이 없습니다.",
  "console.agentStatus.reportingNormally":
    "{place}에서 정상적으로 보고 중입니다.",
  "console.agentStatus.stillStarting": "아직 {place}에서 시작 중입니다.",
  "console.agentStatus.noReportOn": "{place}에서 이 봇의 보고가 없습니다.",
  "console.agentStatus.setupFailed": "{place}에서 이 봇을 설정하지 못했습니다.",
  "console.agentStatus.reportsHidden": "보고가 사용자에게 표시되지 않습니다.",
  "console.agentStatus.nothingRunsYet": "아직 실행 중인 것이 없습니다.",

  // The bot's status card (agents/[agent]/_components/bot-status-card.tsx):
  // how long the state has held, where the time is a tooltip element the
  // card puts at {time}.
  "console.botStatus.since": "{time}부터",
  "console.botStatus.sinceFor": "{time}부터 — {duration}",

  // What a person reads when garam refuses a request or cannot be
  // reached.
  "console.refusal.unauthenticated":
    "세션이 종료되었습니다. 계속하려면 다시 로그인하세요.",
  "console.refusal.permissionDenied":
    "이 작업을 할 권한이 없습니다. 조직의 소유자 또는 관리자가 권한을 부여할 수 있습니다.",
  "console.refusal.notFound":
    "더 이상 존재하지 않습니다. 삭제되었을 수 있습니다. 페이지를 새로고침해 지금 있는 것을 확인하세요.",
  "console.refusal.alreadyExists":
    "이미 존재하므로 아무것도 변경하지 않았습니다.",
  "console.refusal.tooManyRequests":
    "garam이 너무 많은 요청을 받고 있습니다. 잠시 후 다시 시도하세요.",
  "console.refusal.unreachable":
    "지금은 garam에 닿을 수 없습니다. 잠시 후 다시 시도하세요.",
  "console.refusal.invitation.notFound":
    "올바른 초대 링크가 아닙니다. 링크 전체를 열었는지 확인하거나 새로운 초대를 요청하세요.",
  "console.refusal.invitation.spent":
    "이 초대는 더 이상 사용할 수 없습니다. 이미 수락되었거나 만료되었습니다. 조직 관리자에게 새로운 초대를 요청하세요.",
  "console.refusal.deviceCode.invalid":
    "승인을 기다리는 코드가 아닙니다. 터미널의 코드와 대조해 확인하거나 garam login을 다시 실행하세요. 코드는 10분 동안 유효합니다.",
  "console.refusal.session.ended": "그 세션은 이미 종료되었습니다.",
  "console.refusal.order.limited":
    "이 주문은 접수되지 않았습니다. 판매자가 오늘 더는 주문을 받지 않거나, 이번 달에는 더 받지 않거나, 봇이 허락된 시간을 모두 사용했습니다. 잠시 후 다시 시도하세요.",
  "console.refusal.invitation.alreadyMember": "이미 이 조직의 구성원입니다.",
  "console.refusal.register.usernameTaken":
    "이미 사용 중인 사용자 이름입니다. 다른 이름을 선택하세요.",
  "console.refusal.reason.change_not_applied":
    "변경 사항이 저장되었지만 아직 적용되지 않았습니다. 잠시 후 다시 확인하세요. 요청을 반복하지 마세요.",
  "console.refusal.reason.change_refused":
    "변경 사항이 저장되었지만 정책 서비스가 거부하여 스스로 적용되지 않습니다. 요청을 반복하지 말고, garam을 운영하는 담당자에게 확인해 달라고 요청하세요.",
  "console.refusal.reason.invitation_accepted":
    "이 초대는 이미 사용되었습니다. 조직 관리자에게 새로운 초대를 요청하세요.",
  "console.refusal.reason.invitation_expired":
    "이 초대는 만료되었습니다. 조직 관리자에게 새로운 초대를 보내 달라고 요청하세요.",
  "console.refusal.reason.invitation_other_account":
    "이 초대는 이 계정이 로그인할 때 쓰는 이메일과 다른 주소로 보낸 것입니다. 그 주소의 계정으로 로그인해 받으세요.",
  "console.refusal.reason.mail_unconfigured":
    "이 garam은 이메일을 보내지 않습니다. 초대 링크를 복사해 직접 보내세요.",
  "console.refusal.reason.mail_suppressed":
    "이 주소로 보낸 메일이 반송되었거나 스팸으로 신고되어 garam이 보내지 않습니다. 대신 링크를 만드세요.",
  "console.refusal.reason.mail_rate_limited":
    "이 조직이 지금 보낼 수 있는 초대 메일을 다 보냈습니다. 한 시간 뒤에 다시 하거나 대신 링크를 만드세요.",
  "console.refusal.reason.mail_failed":
    "초대 메일을 보내지 못해 초대를 만들지 않았습니다. 다시 하거나 대신 링크를 만드세요.",
  "console.refusal.reason.key_issuance_unconfigured":
    "이 garam은 운영자 키를 발급하지 않습니다. 머신 토큰 URL이 설정되어 있지 않습니다. garam을 운영하는 담당자가 설정합니다.",
  "console.refusal.reason.last_owner":
    "조직에는 소유자가 한 명 이상 필요합니다. 먼저 다른 구성원을 소유자로 만들거나 조직을 삭제하세요.",
  "console.refusal.reason.org_busy":
    "조직이 바뀌는 중이라 요청을 처리하지 못했습니다. 잠시 후 다시 시도하세요.",
  "console.refusal.reason.cluster_subscription":
    "클러스터에서 도는 봇은 API 키로 모델에 닿습니다. 로그인 방법을 API 키로 바꿔 저장하세요.",
  "console.refusal.reason.no_model_route":
    "클러스터에 모델 경로와 키를 먼저 등록하세요. 봇은 그 경로로 모델에 닿으므로, 경로 없이는 만들지 않습니다.",
  "console.refusal.reason.cluster_update_needed":
    "클러스터의 커넥터를 먼저 올려 주세요.",
  "console.refusal.hostNotListed":
    "{host}은(는) 조직의 정한 주소에 없습니다. 조직의 일반 설정에서 더하세요.",
  "console.refusal.reason.plugins_unsupported":
    "이 봇의 클러스터는 아직 워크스페이스 플러그인을 받지 않습니다. 정의가 인터페이스 1 릴리스 0.15.0보다 오래되었거나, garam이 그것이 무엇인지 알 수 없습니다. 클러스터를 운영하는 담당자가 업그레이드합니다.",
  "console.refusal.unmapped":
    "garam이 이 요청을 완료하지 못했습니다. 다음과 같이 답했습니다. “{message}”",
  "undo.action": "되돌리기",
  "toast.close": "닫기",
  "toast.region": "알림",
  "undo.failed": "잠시 후 다시 해 주세요.",
  "undo.notUndone": "되돌리지 못했습니다.",
  "undo.roleFailed": "{name} 님의 역할을 바꾸지 못했습니다.",
  "undo.suspendFailed": "{name} 님을 정지하지 못했습니다.",
  "undo.resumeFailed": "{name} 님을 재개하지 못했습니다.",
  "undo.removeFailed": "{name} 님을 내보내지 못했습니다.",
  "undo.cancelFailed": "초대를 취소하지 못했습니다.",
  "undo.removing": "{name} 님을 내보냅니다.",
  "undo.removed": "{name} 님을 내보냈습니다.",
  "undo.roleChanging": "{name} 님을 {role}(으)로 바꾸는 중…",
  "undo.roleChanged": "{name} 님이 {role}(이)가 되었습니다.",
  "undo.suspending": "{name} 님을 정지하는 중…",
  "undo.suspended": "{name} 님이 정지되었습니다.",
  "undo.resuming": "{name} 님을 재개하는 중…",
  "undo.resumed": "{name} 님이 재개되었습니다.",
  "console.memberList.suspendItem": "정지",
  "console.memberList.resumeItem": "재개",
  "console.memberList.suspendedChip": "정지됨",
  "undo.cancelling": "초대를 취소합니다.",
  "undo.cancelled": "초대를 취소했습니다.",
  "console.memberList.removeItem": "조직에서 내보내기",

  "console.account.title": "내 계정",
  "console.account.other": "앱과 다른 계정으로 로그인되어 있습니다",
  "console.account.current": "지금 계정: {name}",
  "console.account.switch": "다른 계정으로 로그인",
  "console.account.changed":
    "이 브라우저의 로그인 계정이 바뀌어 아무것도 하지 않았습니다. 화면을 새로 고쳐 주세요.",
  "console.inApp.title": "이 일은 앱에서 합니다",
  "console.inApp.download": "앱 내려받기",

  "console.group.access": "사람과 권한",
  "console.group.bots": "봇",
  "console.group.org": "조직",
  "console.menu.members": "구성원",
  "console.menu.teams": "팀",
  "console.menu.permissions": "권한",
  "console.menu.access": "접근 기록",
  "console.menu.work": "일",
  "console.menu.clusterBots": "클러스터 봇",
  "console.menu.skills": "스킬",
  "console.menu.connectors": "커넥터",
  "console.menu.products": "제품",
  "console.menu.settings": "설정",
  "console.help": "도움말",
  "console.menu": "콘솔",
  "console.menu.open": "메뉴 열기",
  "console.menu.close": "메뉴 닫기",
  "console.crumbs": "현재 위치",
  "console.search": "구성원, 팀, 규칙 검색",
  "console.search.open": "검색",
  "console.search.close": "검색 닫기",
  "console.search.reading": "찾는 중…",
  "console.search.none": "찾은 것이 없습니다",
  "console.search.failed": "검색이 응답하지 않았습니다.",
  "console.kind.rules": "규칙",
  "console.kind.bots": "봇",
  "console.kind.projects": "프로젝트",
  "console.roleOf": "{org} {role}",
  "console.themeSystem": "시스템 설정과 같게",
};
