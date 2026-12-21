// The words of the bot profile panel and of the Bots table's place tag
// (garam ADR-0365), in Korean: a record of every English word, so one
// missing here fails the type check.
import type { botProfileEn } from "./bot-profile.en";

export const botProfileKo: Record<keyof typeof botProfileEn, string> = {
  "botProfile.title": "프로필",
  "botProfile.close": "프로필 닫기",
  "botProfile.chat": "대화하기",
  "botProfile.settings": "설정",
  "botProfile.runsOn": "실행 위치",
  "botProfile.owner": "소유자",
  "botProfile.place.pc": "소유자의 PC",
  "botProfile.place.cluster": "조직 클러스터",
  "botProfile.unreadable": "{what}을(를) 읽지 못했습니다.",
  "botProfile.refused": "{what}을(를) 볼 권한이 없습니다.",
  "botProfile.missing.cluster": "조직 클러스터의 봇",
  "botProfile.missing.registered": "구성원이 등록한 봇",
} as const;
