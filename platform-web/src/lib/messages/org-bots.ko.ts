// The words of the screen that makes an organization's bot, in Korean: a
// record of every English word, so one missing here fails the type check.
import type { orgBotsEn } from "./org-bots.en";

export const orgBotsKo: Record<keyof typeof orgBotsEn, string> = {
  "orgBots.title": "봇 만들기",
  "orgBots.open": "봇 만들기",
  "orgBots.description":
    "조직의 봇을 조직의 클러스터 하나에 둡니다. 엔진은 구독으로 로그인하지 않는 한, 클러스터에 등록한 모델 경로의 API 키로 모델에 닿습니다.",
  "orgBots.unread": "garam이 봇을 둘 곳을 읽지 못했습니다.",
  "orgBots.refused": "이 조직의 봇이 도는 곳을 볼 권한이 없습니다.",
  "orgBots.noPlace":
    "이 조직에는 봇을 둘 클러스터가 아직 없습니다. 실행 위치 화면에서 먼저 등록하세요: 봇 커넥터를 설치하고, 봇 호스팅을 허락하고, 그 인스턴스를 만드세요.",
  "orgBots.noModelRoute":
    "클러스터에 모델 경로와 키를 먼저 등록하세요. 봇은 그 경로로 모델에 닿으므로, 경로 없이는 만들지 않습니다.",
  "orgBots.modelKeysLink": "설정의 모델 키",
  "orgBots.noKeyForEngine":
    "이 조직에는 {harness}용 모델 키가 없습니다. 다른 엔진을 고르거나, 설정에서 그 엔진용 키를 더하세요.",
  "orgBots.place": "클러스터",
  "orgBots.defaultCluster": "{name} (기본 클러스터)",
  "orgBots.namespace": "네임스페이스",
  "orgBots.namespaceHint": "그 클러스터에서 봇이 도는 네임스페이스입니다.",
  "orgBots.name": "이름",
  "orgBots.nameHint":
    "클러스터의 이름처럼 영어 소문자, 숫자, 하이픈으로 씁니다.",
  "orgBots.role": "역할",
  "orgBots.roleHint": "봇이 조직에서 하는 일을 몇 마디로 씁니다.",
  "orgBots.harness": "엔진",
  "orgBots.model": "모델",
  "orgBots.modelHint": "모델 키가 허락한 모델 하나입니다.",
  "orgBots.modelHintAny": "비우면 엔진의 기본 모델입니다.",
  "orgBots.route": "모델 경로",
  "orgBots.routeHint": "봇이 모델에 닿을 때 쓰는 모델 키입니다.",
  "orgBots.accounts": "계정",
  "orgBots.accountsHint":
    "엔진이 쓸 클러스터의 AI 계정을 쉼표로 나눠 적습니다. 비우면 클러스터의 순서대로 모두 씁니다.",
  "orgBots.auth": "엔진 로그인",
  "orgBots.authApiKey": "API 키",
  "orgBots.authApiKeyHint":
    "엔진이 모델 경로의 키로 모델에 닿습니다. 기본값입니다.",
  "orgBots.authSubscription": "구독",
  "orgBots.authSubscriptionHint":
    "작업 공간 터미널에서 사람이 엔진에 직접 로그인할 때만 고릅니다.",
  "orgBots.submit": "봇 만들기",
  "orgBots.submitting": "만드는 중…",
  "orgBots.invalid":
    "봇의 이름과 역할을 넣고, 이름은 영어 소문자, 숫자, 하이픈으로 쓰세요.",
  "orgBots.declared": "{name}을(를) 만들었습니다.",
  "orgBots.see": "클러스터에서 보기",
};
