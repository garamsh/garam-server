// The words of an org bot's screen view in Korean: a record of every
// English word, so one missing here fails the type check.
import type { botScreenEn } from "./bot-screen.en";

export const botScreenKo: Record<keyof typeof botScreenEn, string> = {
  "botScreen.title": "화면",
  "botScreen.description":
    "이 봇 작업 공간의 화면입니다. 보기로 열리며, 쓰려면 조작하기를 누르세요.",
  "botScreen.workspace": "작업 공간",
  "botScreen.show": "화면 보기",
  "botScreen.operate": "조작하기",
  "botScreen.watch": "보기만",
  "botScreen.stop": "끝내기",
  "botScreen.screen": "봇의 화면",
  "botScreen.refused":
    "화면이 연결을 거절했습니다. 이 봇을 볼 수 있는 구성원만 화면을 볼 수 있습니다.",
  "botScreen.lost": "화면과의 연결이 끊어졌습니다.",
  "botScreen.unreachable":
    "지금 garam이나 봇의 클러스터에 닿을 수 없습니다. 클러스터는 스스로 다시 연결하니 잠시 뒤에 다시 해 보세요.",
  "botScreen.unconfigured":
    "이 garam은 미리보기를 제공하지 않아 화면을 보여 주지 않습니다.",
};
