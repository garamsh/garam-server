// The words of an org bot's model usage, in Korean: a record of every
// English word, so one missing here fails the type check.
import type { botModelUsageEn } from "./bot-model-usage.en";

export const botModelUsageKo: Record<keyof typeof botModelUsageEn, string> = {
  "botModelUsage.title": "모델 사용량",
  "botModelUsage.period": "이번 달, {since}부터",
  "botModelUsage.none": "이번 달에 이 봇이 쓴 모델이 없습니다.",
  "botModelUsage.refused": "모델 사용량을 볼 권한이 없습니다.",
  "botModelUsage.unread": "garam이 이 봇의 모델 사용량을 읽지 못했습니다.",
  "botModelUsage.model": "{model} ({route} 경로)",
  "botModelUsage.usageLine": "{requests}, {input}, {output}, 거절 {refused}개",
  "botModelUsage.requests.one": "요청 {count}개",
  "botModelUsage.requests.other": "요청 {count}개",
  "botModelUsage.tokensIn.one": "입력 토큰 {count}개",
  "botModelUsage.tokensIn.other": "입력 토큰 {count}개",
  "botModelUsage.tokensOut.one": "출력 토큰 {count}개",
  "botModelUsage.tokensOut.other": "출력 토큰 {count}개",
  "botModelUsage.limitsReached.one": "한도에 {count}번 닿음, 마지막",
  "botModelUsage.limitsReached.other": "한도에 {count}번 닿음, 마지막",
  "botModelUsage.limitName.requests": "분당 요청",
  "botModelUsage.limitName.tokens": "하루 토큰",
  "botModelUsage.note":
    "모델 사용량은 클러스터의 LLM 게이트웨이가 알려 준 그대로이며 참고용입니다. 요금제 한도에는 세지 않습니다.",
};
