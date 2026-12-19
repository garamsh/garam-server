// The words of an org bot's workspace ports and their preview, in
// Korean: a record of every English word, so one missing here fails the
// type check.
import type { botPortsEn } from "./bot-ports.en";

export const botPortsKo: Record<keyof typeof botPortsEn, string> = {
  "botPorts.title": "포트",
  "botPorts.description":
    "봇이 작업 공간에서 연 포트(개발 서버 등)를 열어 브라우저로 미리 봅니다. 이 봇을 볼 수 있는 구성원만 미리보기를 열 수 있습니다.",
  "botPorts.workspace": "작업 공간",
  "botPorts.workspaceHint": "작업 공간 이름(예: main)",
  "botPorts.show": "포트 보기",
  "botPorts.none": "이 작업 공간에 열린 포트가 없습니다.",
  "botPorts.port": "포트",
  "botPorts.open": "포트 열기",
  "botPorts.close": "닫기",
  "botPorts.preview": "미리보기 열기",
  "botPorts.noAddress": "미리보기 주소 없음",
  "botPorts.unreachable":
    "지금 garam이나 봇의 클러스터에 닿을 수 없습니다. 클러스터는 스스로 다시 연결하니 잠시 뒤에 다시 해 보세요.",
  "botPorts.unconfigured": "이 garam은 미리보기를 제공하지 않습니다.",
};
