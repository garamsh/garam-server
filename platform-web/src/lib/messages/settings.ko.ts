// The words of the organization settings leftovers in Korean.
import type { settingsEn } from "./settings.en";

export const settingsKo: Record<keyof typeof settingsEn, string> = {
  "settings.delete.button": "조직 삭제",
  "settings.delete.title": "{name}을(를) 삭제할까요?",
  "settings.delete.consequence": "조직과 그 안의 모든 것을 영구히 삭제합니다.",
  "settings.delete.pending": "삭제하는 중…",
  "settings.delete.unknown": "삭제되는 항목을 알 수 없습니다",
  "settings.delete.forbidden":
    "garam은 삭제로 사라지는 항목을 조직을 삭제할 수 있는 사람에게만 알려 주며, 회원님에게는 답하지 않았습니다.",
  "settings.delete.unreachable":
    "지금 garam에 연결할 수 없어 삭제되는 항목을 알 수 없습니다. 잠시 뒤에 다시 시도하세요.",
  "settings.delete.nothing": "그 밖에 가진 것이 아직 없습니다.",
  "settings.delete.takes": "함께 사라지는 것:",
  "settings.kind.members.one": "멤버십",
  "settings.kind.members.many": "멤버십",
  "settings.kind.groups.one": "팀",
  "settings.kind.groups.many": "팀",
  "settings.kind.projects.one": "프로젝트",
  "settings.kind.projects.many": "프로젝트",
  "settings.kind.bots.one": "에이전트",
  "settings.kind.bots.many": "에이전트",
  "settings.kind.operators.one": "오퍼레이터",
  "settings.kind.operators.many": "오퍼레이터",
  "settings.kind.policies.one": "정책",
  "settings.kind.policies.many": "정책",
  "settings.kind.invitations.one": "초대",
  "settings.kind.invitations.many": "초대",
  "settings.signers.access.none": "garam이 관리하지 않음",
  "settings.signers.access.read": "클러스터 운영자가 설정",
  "settings.signers.access.write": "garam이 관리함",
  "settings.signers.intro":
    "클러스터가 워크스페이스 플러그인과 이미지에 대해 신뢰하는 서명자입니다. 정책에는 키와 신원만 적고 비밀은 절대 적지 않습니다.",
  "settings.signers.none": "이 조직에 보관된 신뢰 서명자가 없습니다.",
  "settings.signers.notWritable":
    "garam이 신뢰 서명자를 쓸 수 있는 클러스터가 없어, 각 클러스터의 운영자가 설정합니다.",
  "settings.signers.required": "서명이 필요합니다.",
  "settings.signers.notRequired": "서명이 필요하지 않습니다.",
  "settings.signers.keys.one": "키 또는 인증서 1개",
  "settings.signers.keys.many": "키 또는 인증서 {count}개",
  "settings.signers.withRoot": "{keys} 보관, 신뢰 루트 포함.",
  "settings.signers.withoutRoot": "{keys} 보관.",
  "settings.signers.label": "신뢰 서명자",
  "settings.signers.hint":
    "JSON 형식의 TrustPolicy 명세: requireSignature, cosign, notation.",
  "settings.save": "저장",
  "settings.saving": "저장하는 중…",
  "settings.saved": "저장했습니다.",
  "settings.signers.clear": "신뢰 서명자 보관 중지",
  "settings.signers.clearing": "지우는 중…",
  "settings.rename.name": "이름",
  "settings.rename.saved": "{name}(으)로 저장했습니다",
};
