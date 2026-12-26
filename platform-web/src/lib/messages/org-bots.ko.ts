// The words of the screen that makes an organization's bot, in Korean: a
// record of every English word, so one missing here fails the type check.
import type { orgBotsEn } from "./org-bots.en";

export const orgBotsKo: Record<keyof typeof orgBotsEn, string> = {
  "orgBots.noModelRoute":
    "이 클러스터에는 쓸 수 있는 모델이 없어서 봇을 만들 수 없습니다.",
  "orgBots.noUsableModel": "이 클러스터에는 지금 쓸 수 있는 모델이 없습니다.",
  "orgBots.modelSetup": "모델 추가하는 방법",
  "orgBots.modelAsk": "관리자에게 모델을 추가해 달라고 하세요.",
  "orgBots.noKeyForEngine":
    "이 클러스터에는 {harness}용 모델 경로가 없습니다. 다른 엔진을 고르거나, 클러스터에 그 엔진용 경로를 등록하세요.",
  "orgBots.place": "어디서 실행",
  "orgBots.placeOnly": "어디서 실행: {place}",
  "orgBots.placeUnconnected": "{place} (연결된 적 없음)",
  "orgBots.changeNamespace": "네임스페이스 바꾸기",
  "orgBots.namespace": "네임스페이스",
  "orgBots.namespaceHint": "그 클러스터에서 봇이 도는 네임스페이스입니다.",
  "orgBots.name": "이름",
  "orgBots.nameHint":
    "클러스터의 이름처럼 영어 소문자, 숫자, 하이픈으로 씁니다.",
  "orgBots.role": "역할",
  "orgBots.roleHint": "봇이 조직에서 하는 일을 몇 마디로 씁니다.",
  "orgBots.harness": "엔진",
  "orgBots.engineSection": "엔진과 모델",
  "orgBots.model": "모델",
  "orgBots.modelChoose": "모델 고르기",
  "orgBots.modelSearch": "모델 검색",
  "orgBots.modelNone": "찾는 모델이 없습니다.",
  "orgBots.modelRecommended": "추천",
  "orgBots.modelOther": "기타",
  "orgBots.modelEngine": "엔진의 기본 모델",
  "orgBots.modelGone":
    "{model} 모델은 이제 쓸 수 없습니다. 다른 모델을 골라 저장하세요.",
  "orgBots.modelHintAny": "비우면 엔진의 기본 모델입니다.",
  "orgBots.route": "모델 경로",
  "orgBots.routeHint":
    "봇이 이 클러스터에서 키로 모델에 닿을 경로입니다. garam은 경로를 이름으로만 알고 키는 모릅니다.",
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
  "orgBots.editTitle": "설정 고치기",
  "orgBots.editSave": "저장",
  "orgBots.editSaving": "저장 중…",
  "orgBots.editSaved": "저장했습니다.",
  "orgBots.editInvalid": "모델, 모델 경로, 크기를 확인하세요.",
  "orgBots.editConflict":
    "다른 사람이 이 봇을 고쳤습니다. 저장하지 않았습니다. 다시 읽고 고치세요.",
  "orgBots.editReload": "다시 읽기",
  "bots.ai": "AI",
  "bots.clear": "선택 해제",
  "bots.everywhere": "전체",
  "bots.menu": "메뉴",
  "bots.name": "이름",
  "bots.pick": "{name} 선택",
  "bots.pickAll": "모두 선택",
  "bots.picked": "{count}개 선택됨",
  "bots.state": "상태",
  "bots.where": "실행 위치",
  "bots.works": "{name}의 하는 일 {count}개 펼치기",
  "bots.worksFold": "{name}의 하는 일 접기",
  "orgBots.sizeSection": "컴퓨터 크기",
  "orgBots.sizeCpu": "CPU 코어",
  "orgBots.sizeCpuHint": "예: 2, 500m",
  "orgBots.sizeMemory": "메모리",
  "orgBots.sizeMemoryHint": "예: 4Gi",
  "orgBots.sizeDisk": "저장 공간",
  "orgBots.sizeDiskHint":
    "예: 20Gi. 줄일 수 없습니다. 늘리기는 클러스터가 지원할 때만 됩니다.",
  "orgBots.sizeDefault": "클러스터의 기본값",
};
