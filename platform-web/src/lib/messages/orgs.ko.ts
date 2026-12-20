// The words of the organizations list, the create form, joining by an
// invitation link and the invitation page, in Korean. Merged into `ko`
// in ko.ts.
import type { orgsEn } from "./orgs.en";

export const orgsKo: Record<keyof typeof orgsEn, string> = {
  "orgs.pageTitle": "조직 — garam",
  "orgs.title": "조직",
  "orgs.subject": "내 조직",
  "orgs.new": "새 조직",
  "orgs.createCard": "조직 만들기",
  "orgs.create": "만들기",
  "orgs.joinCard": "조직에 참여하기",
  "orgs.new.pageTitle": "새 조직 — garam",
  "orgs.new.description": "당신이 이 조직의 첫 소유자가 됩니다.",
  "orgs.new.section": "조직",
  "orgs.new.name": "이름",
  "orgs.new.creating": "만드는 중…",
  "orgs.new.create": "조직 만들기",
  "orgs.join.link": "초대 링크",
  "orgs.join.submit": "참여",
  "orgs.join.invalid": "초대 링크가 아닙니다.",
  "invitation.pageTitle": "초대 — garam",
  "invitation.title": "초대",
  "invitation.description": "초대를 받으면 역할을 맡아 조직에 참여합니다.",
  "invitation.subject": "이 초대",
  "invitation.goToOrgs": "내 조직으로 가기",
  "invitation.joinTitle": "{org}에 참여",
  "invitation.invited": "{org}에 {role}로 초대받았습니다.",
  "invitation.accepting": "수락하면 그 역할로 조직에 추가됩니다.",
  "invitation.joiningAs": "{role}로 참여",
  "invitation.role.owner": "소유자",
  "invitation.role.admin": "관리자",
  "invitation.role.member": "구성원",
  "invitation.joining": "참여하는 중…",
  "invitation.notNow": "나중에",
  "invitation.notFound.title": "유효하지 않은 초대 링크입니다",
  "invitation.notFound.body":
    "링크 전체를 열었는지 확인하거나, 초대한 구성원에게 새 링크를 요청하세요.",
  "invitation.used.title": "이미 사용한 초대입니다",
  "invitation.used.body":
    "{org} 초대는 한 번만 쓸 수 있습니다. 아직 참여하지 않았다면 {org}의 관리자에게 새 초대를 요청하세요.",
  "invitation.expired.title": "만료된 초대입니다",
  "invitation.expired.body": "{org}의 관리자에게 새 초대를 요청하세요.",
};
