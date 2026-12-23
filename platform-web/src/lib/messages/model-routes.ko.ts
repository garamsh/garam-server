// The words that show an organization's model routes, in Korean: a
// record of every English word, so one missing here fails the type check.
import type { modelRoutesEn } from "./model-routes.en";

export const modelRoutesKo: Record<keyof typeof modelRoutesEn, string> = {
  "modelRoutes.keyMissing":
    "이 경로가 가리키는 키가 클러스터에 없어서, 이 경로를 쓰는 봇은 모델에 닿지 못합니다.",
  "modelRoutes.rejected":
    "클러스터가 이 경로를 거부해서, 이 경로를 쓰는 봇은 모델에 닿지 못합니다.",
  "modelRoutes.unknown":
    "이 경로가 동작하는지 클러스터가 아직 알리지 않았습니다.",
  "modelRoutes.notReady":
    "클러스터가 이 경로는 동작하지 않는다고 알렸습니다 ({reason}).",
};
