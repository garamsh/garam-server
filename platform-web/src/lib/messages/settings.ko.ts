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
  "settings.delete.app": "{name} 커넥터 (설치한 다른 조직 {n}곳에서 제거)",
  "settings.delete.cluster": "{name}에 있는 봇 {n}개의 저장소",
  "settings.delete.keeps": "남는 것:",
  "settings.delete.orders": "다른 사람이 넣은 주문 {n}건",
  "settings.delete.clusterKept":
    "{name}에 있는 봇 {n}개와 저장소 (지금 연결할 수 없음)",
  "settings.delete.changed":
    "그사이 구성원, 커넥터를 설치한 조직 또는 클러스터의 연결이 바뀌었습니다. 위의 내용을 다시 확인하세요.",
  "settings.delete.busy":
    "클러스터에서 봇과 저장소를 아직 지우고 있습니다. 잠시 뒤에 다시 삭제하세요.",
  "settings.kind.members.one": "멤버십",
  "settings.kind.members.many": "멤버십",
  "settings.kind.groups.one": "팀",
  "settings.kind.groups.many": "팀",
  "settings.kind.projects.one": "프로젝트",
  "settings.kind.projects.many": "프로젝트",
  "settings.kind.bots.one": "봇",
  "settings.kind.bots.many": "봇",
  "settings.kind.operators.one": "오퍼레이터",
  "settings.kind.operators.many": "오퍼레이터",
  "settings.kind.policies.one": "정책",
  "settings.kind.policies.many": "정책",
  "settings.kind.invitations.one": "초대",
  "settings.kind.invitations.many": "초대",
  "settings.save": "저장",
  "settings.saving": "저장하는 중…",
  "settings.saved": "저장했습니다.",
  "settings.rename.name": "이름",
  "settings.rename.saved": "{name}(으)로 저장했습니다",
  "settings.title": "설정",
  "settings.pageTitle": "설정 — garam",
  "settings.subject": "이 조직의 설정",
  "settings.general": "일반",
  "settings.identifier": "식별자",
  "settings.nameTerm": "이름",
  "settings.deleteThis": "이 조직 삭제",
  "settings.sectionsOf": "{title} 섹션",
  "settings.dangerZone": "위험 구역",
};
