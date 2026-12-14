// The words of the screen where a member reads the mail an
// administrator sent to every member (ADR-0282), in Korean. Merged
// into `ko` in ko.ts.
import type { orgMailEn } from "./org-mail.en";

export const orgMailKo: Record<keyof typeof orgMailEn, string> = {
  "orgMail.title": "모든 구성원에게 온 메일",
  "orgMail.description":
    "이 조직의 관리자가 모든 구성원에게 보낸 메일입니다. 답장할 수 없습니다.",
  "orgMail.pageTitle": "모든 구성원에게 온 메일 — garam",
  "orgMail.older": "이전 메일 보기",
  "orgMail.newest": "최신 메일로 돌아가기",
  "orgMail.pages": "메일 페이지",
  "orgMail.from": "{sender} 님이 보냄",
  "orgMail.none": "아직 모든 구성원에게 보낸 메일이 없습니다.",
  "orgMail.unreachable": "메일을 읽지 못했습니다. 잠시 후 다시 시도하세요.",
  "orgMail.readRefused": "이 메일을 읽을 수 없습니다.",
};
