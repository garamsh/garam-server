// The places screen's words in Korean: a record of every English word,
// so one missing here fails the type check.
import type { placesEn } from "./places.en";

export const placesKo: Record<keyof typeof placesEn, string> = {
  "places.hostIsolation.isolated": "격리됨",
  "places.hostIsolation.on_this_pc": "격리 없음: PC의 파일에 닿음",
  "places.hostIsolation.unknown": "격리 상태 알림 없음",
};
