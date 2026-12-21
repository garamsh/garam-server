// The one word each state of a bot is shown with, in Korean. Merged
// into `ko` in ko.ts.
import type { botStatusEn } from "./bot-status.en";

export const botStatusKo: Record<keyof typeof botStatusEn, string> = {
  "botStatus.working": "작동 중",
  "botStatus.starting": "시작 중",
  "botStatus.notResponding": "응답 없음",
  "botStatus.setupFailed": "설정 실패",
  "botStatus.placeOffline": "클러스터 끊김",
  "botStatus.notPlaced": "배치되지 않음",
  "botStatus.stopped": "멈춤",
  "botStatus.noReport": "아직 보고 없음",
};
