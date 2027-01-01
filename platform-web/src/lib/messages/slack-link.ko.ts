import type { slackLinkEn } from "./slack-link.en";

// 내 Slack 계정을 연결하는 화면의 말. ko.ts에서 `ko`에 합칩니다.
export const slackLinkKo: Record<keyof typeof slackLinkEn, string> = {
  "slackLink.title": "내 Slack 계정 연결",
  "slackLink.subject": "내 Slack 계정",
  "slackLink.body":
    "연결하면 Slack에서 {who} 이름으로 {org}의 봇을 부를 수 있습니다.",
  "slackLink.asks":
    "가람은 Slack에 내가 누구인지만 묻습니다. 비밀번호나 토큰은 보관하지 않습니다.",
  "slackLink.start": "Slack에 로그인",
  "slackLink.starting": "Slack을 여는 중…",
  "slackLink.again": "Slack에 다시 로그인",
  "slackLink.linked": "내 Slack 계정을 연결했습니다.",
  "slackLink.linkedNamed": "내 Slack 계정 {name}을(를) 연결했습니다.",
  "slackLink.back": "이제 앱으로 돌아가도 됩니다.",
  "slackLink.notConnected": "{org}에는 Slack이 연결되어 있지 않습니다.",
  "slackLink.notConnectedBody":
    "소유자나 관리자가 커넥터 화면에서 연결할 수 있습니다.",
  "slackLink.failed": "내 Slack 계정을 연결하지 못했습니다.",
  "slackLink.slack_other_workspace":
    "{org}이(가) 연결한 Slack 워크스페이스가 아닌 곳에 로그인했습니다. {org}의 워크스페이스로 다시 로그인해 주세요.",
  "slackLink.slack_denied": "Slack에서 허용하지 않아 연결하지 못했습니다.",
  "slackLink.slack_account_taken":
    "이 Slack 계정은 다른 구성원이 이미 연결했습니다.",
  "slackLink.slack_link_expired":
    "10분 안에 이 브라우저에서 끝내지 못했습니다.",
  "slackLink.slack_no_answer":
    "Slack이 답하지 않았습니다. 잠시 뒤 다시 해 주세요.",
  "slackLink.startInApp": "앱에서 다시 시작해 주세요.",
};
