// The words that show an organization's model routes, in Korean: a
// record of every English word, so one missing here fails the type check.
import type { modelRoutesEn } from "./model-routes.en";

export const modelRoutesKo: Record<keyof typeof modelRoutesEn, string> = {
  "modelRoutes.title": "모델 경로",
  "modelRoutes.intro":
    "API 키로 로그인하는 봇은 클러스터에 등록한 경로로 모델에 닿습니다. garam은 키를 받지 않습니다.",
  "modelRoutes.limits": "지출 한도는 클러스터와 공급자에서 정합니다.",
  "modelRoutes.guide": "클러스터에 경로와 키를 등록하는 법",
  "modelRoutes.none": "아직 모델 경로가 없습니다.",
  "modelRoutes.unread": "garam이 모델 경로를 읽지 못했습니다.",
  "modelRoutes.ready": "사용 가능",
  "modelRoutes.keyMissing":
    "이 경로가 가리키는 키가 클러스터에 없어서, 이 경로를 쓰는 봇은 모델에 닿지 못합니다.",
  "modelRoutes.rejected":
    "클러스터가 이 경로를 거부해서, 이 경로를 쓰는 봇은 모델에 닿지 못합니다.",
  "modelRoutes.unknown":
    "이 경로가 동작하는지 클러스터가 아직 알리지 않았습니다.",
  "modelRoutes.notReady":
    "클러스터가 이 경로는 동작하지 않는다고 알렸습니다 ({reason}).",
};
