// The words of the People directory in Korean: a record of every
// English word.
import type { peopleEn } from "./people.en";

export const peopleKo: Record<keyof typeof peopleEn, string> = {
  "people.subject": "이 조직의 사람과 봇",
  "people.title": "사람",
  "people.pageTitle": "사람 — garam",
  "people.kinds": "보기",
  "people.kind.all": "전체",
  "people.kind.people": "사람",
  "people.kind.bots": "봇",
  "people.bot": "봇",
  "people.you": "나",
  "people.owner": "소유자: {owner}",
  "people.noName": "이름이 기록되지 않았어요",
  "people.empty": "아직 아무도 없어요.",
  "people.manage": "구성원 초대 및 관리",
  "people.unreachable":
    "garam이 응답하지 않았어요. 잠시 후 다시 시도해 주세요.",
  "people.partRefused": "이 조직의 봇을 볼 수 없어요.",
  "people.presence.online": "접속 중",
  "people.presence.away": "자리 비움",
  "people.presence.offline": "오프라인",
  "people.presenceRefused": "누가 접속 중인지 볼 수 없어요.",
  "people.presenceUnreachable":
    "garam이 응답하지 않아 접속 상태를 보여 드릴 수 없어요. 잠시 후 다시 시도해 주세요.",
  "people.work.title": "하는 일",
  "people.work.empty": "아직 맡은 일이 없어요.",
  "people.work.state.working": "진행 중",
  "people.work.state.waiting": "대기 중",
  "people.work.state.done": "완료",
  "people.work.moveTo.working": "진행 중으로",
  "people.work.moveTo.waiting": "대기 중으로",
  "people.work.moveTo.done": "완료로",
  "people.work.give": "일 맡기기",
  "people.work.titleLabel": "할 일",
  "people.work.contextLabel": "속한 곳 (선택)",
  "people.work.submit": "일 맡기기",
  "people.work.sending": "맡기는 중…",
  "people.work.refused":
    "저장하지 못했어요. 내용을 확인하고 다시 시도해 주세요.",
  "people.work.unreachable":
    "garam이 응답하지 않았어요. 잠시 후 다시 시도해 주세요.",
  "people.work.partRefused": "이 사람이 맡은 일을 볼 수 없어요.",
};
