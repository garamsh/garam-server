// A bot's plugin section's words in Korean: a record of every English
// word, so one missing here fails the type check.
import type { botPluginsEn } from "./bot-plugins.en";

export const botPluginsKo: Record<keyof typeof botPluginsEn, string> = {
  "botPlugins.title": "플러그인",
  "botPlugins.description":
    "작업 공간에 더 설치하는 프로그램입니다(예: Python, Go). 고른 버전으로 고정됩니다.",
  "botPlugins.garamTools": "garam 도구: 모든 봇에 늘 켜져 있습니다.",
  "botPlugins.none": "설치한 플러그인이 없습니다.",
  "botPlugins.install": "플러그인 설치",
  "botPlugins.unsupported":
    "이 봇의 클러스터는 아직 작업 공간 플러그인을 받지 않습니다. 클러스터의 정의가 interface 1 릴리스 0.15.0 이상인지 알 수 없습니다.",
  "botPlugins.installTitle": "플러그인 설치",
  "botPlugins.choose": "플러그인",
  "botPlugins.choosePlaceholder": "목록에서 고르기",
  "botPlugins.reference": "또는 OCI 참조",
  "botPlugins.referenceHint":
    "빌드된 플러그인, 예: ghcr.io/acme/plugins/terraform",
  "botPlugins.loadVersions": "버전 보기",
  "botPlugins.version": "버전",
  "botPlugins.stale":
    "레지스트리에 닿지 못했습니다. 이 버전 목록은 오래되었을 수 있습니다.",
  "botPlugins.option": "옵션 {name}",
  "botPlugins.save": "설치",
  "botPlugins.cancel": "취소",
  "botPlugins.changeVersion": "버전 바꾸기",
  "botPlugins.saveVersion": "이 버전 쓰기",
  "botPlugins.remove": "지우기",
  "botPlugins.enabled": "켜기와 끄기",
  "botPlugins.included": "기본 포함",
  "botPlugins.state.Pulling": "받는 중",
  "botPlugins.state.Applied": "켜짐",
  "botPlugins.state.Disabled": "꺼짐",
  "botPlugins.state.RestartRequired": "재시작 필요",
  "botPlugins.state.Failed": "실패",
  "botPlugins.state.failedBecause": "실패: {reason}",
  "botPlugins.state.applying": "적용 중",
  "botPlugins.restartNotice":
    "작업 공간을 잠깐 다시 시작해야 합니다. 디스크의 내용은 그대로 남습니다.",
  "botPlugins.restartNow": "지금 다시 시작",
  "botPlugins.restartAsked":
    "다시 시작을 요청했습니다. 작업 공간이 곧 다시 시작합니다.",
};
