import type { slackChannelsEn } from "./slack-channels.en";

// 커넥터의 Slack 앱과 봇을 부르는 채널의 말입니다(garam ADR-0485의 결정
// 2, 7, 15). ko.ts에서 `ko`에 합칩니다.
export const slackChannelsKo: Record<keyof typeof slackChannelsEn, string> = {
  "slackChannels.app": "메시지를 받고 보냅니다",
  "slackChannels.sends":
    "@garam을 초대한 채널의 메시지는 모두 garam에 전해집니다.",
  "slackChannels.title": "채널",
  "slackChannels.subject": "이 조직의 Slack 채널",
  "slackChannels.empty":
    "아직 채널이 없습니다. Slack에서 @garam을 채널에 초대해 주세요.",
  "slackChannels.unconnected": "Slack을 다시 연결하면 채널이 보입니다.",
  "slackChannels.private": "비공개 채널",
  "slackChannels.shared":
    "다른 회사와 함께 쓰는 채널이라 여기서는 봇을 부를 수 없습니다",
  "slackChannels.left": "@garam이 더는 이 채널에 없습니다",
  "slackChannels.noAnswer":
    "Slack이 답하지 않았습니다. 잠시 뒤에 다시 해 주세요.",
  "slackChannels.closed": "지금은 바꿀 수 없습니다",
  "slackChannels.bots": "부를 수 있는 봇",
  "slackChannels.unnamed": "봇 이름이 없을 때",
  "slackChannels.none": "없음",
  "slackChannels.edit": "편집",
  "slackChannels.editNamed": "{name} 편집",
  "slackChannels.readers":
    "게스트와 나중에 들어온 사람도 봇이 여기에 쓴 글을 읽을 수 있습니다. 스레드의 대화는 3일 동안 이어집니다.",
  "slackChannels.add": "추가",
  "slackChannels.addNone":
    "서버에서 도는 봇 가운데 Slack을 쓰는 다른 봇이 없습니다. 봇의 설정에서 Slack을 줄 수 있습니다.",
  "slackChannels.removeNamed": "{name} 빼기",
  "slackChannels.done": "완료",
  "slackChannels.off": "꺼져 있습니다",
  "slackChannels.notGiven": "더는 Slack을 쓰지 않습니다",
  "slackChannels.ownerNotIn": "봇의 주인이 이 채널에 없습니다",
  "slackChannels.unusable": "지금은 부를 수 없습니다",
  "slackChannels.count": "채널 {count}개",
  "slackChannels.countOne": "채널 1개",
  "slackChannels.countNone": "채널 없음",
  "slackChannels.slack_channel_not_found":
    "지금 Slack에서 이 채널을 찾지 못했습니다. @garam과 연결한 내 Slack 계정이 모두 채널에 있는지 확인해 주세요.",
  "slackChannels.slack_channel_shared":
    "다른 회사와 함께 쓰는 채널이라 여기서는 봇을 부를 수 없습니다",
  "slackChannels.slack_not_given":
    "이 봇은 더는 Slack을 쓰지 않습니다. 봇의 설정에서 다시 줄 수 있습니다.",
  "slackChannels.slack_bot_on_computer":
    "이 봇은 주인의 컴퓨터에서 돌아서 아직 Slack에서 부를 수 없습니다.",
};
