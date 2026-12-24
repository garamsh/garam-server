// The words of the screen where a member reads the mail an
// administrator sent to every member (ADR-0282), in Korean. Merged
// into `ko` in ko.ts.
import type { orgMailEn } from "./org-mail.en";

export const orgMailKo: Record<keyof typeof orgMailEn, string> = {
  "orgMail.title": "받은 편지함",
  "orgMail.section": "조직 메일",
  "orgMail.pageTitle": "받은 편지함 — garam",
  "orgMail.older": "이전 메일 보기",
  "orgMail.newest": "최신 메일로 돌아가기",
  "orgMail.pages": "메일 페이지",
  "orgMail.orgUnread": "{name}의 메일을 불러오지 못함",
  "orgMail.outsideUnread": "나간 조직의 메일을 불러오지 못함",
  "orgMail.retryOrg": "{name} 다시 시도",
  "orgMail.olderOf": "{name}의 이전 메일",
  "orgMail.retry": "다시 시도",
  "orgMail.none": "아직 모든 구성원에게 보낸 메일이 없습니다.",
  "orgMail.unreachable": "메일을 읽지 못했습니다. 잠시 후 다시 시도하세요.",
  "orgMail.readRefused": "이 메일을 읽을 수 없습니다.",
};
