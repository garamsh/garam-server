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
  "people.noName": "이름이 기록되지 않았어요",
  "people.empty": "아직 아무도 없어요.",
  "people.manage": "구성원 초대 및 관리",
  "people.unreachable":
    "garam이 응답하지 않았어요. 잠시 후 다시 시도해 주세요.",
  "people.partRefused": "이 조직의 봇을 볼 수 없어요.",
};
