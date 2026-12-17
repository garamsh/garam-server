// An organization's plugin registry credentials' words in Korean: a
// record of every English word, so one missing here fails the type check.
import type { pluginRegistriesEn } from "./plugin-registries.en";

export const pluginRegistriesKo: Record<
  keyof typeof pluginRegistriesEn,
  string
> = {
  "pluginRegistries.title": "플러그인 레지스트리",
  "pluginRegistries.description":
    "조직의 플러그인을 읽어 오는 레지스트리입니다. 자격 증명이 있는 레지스트리는 그 자격 증명으로, 그 호스트에서 이 조직의 플러그인을 읽을 때만 읽습니다. 나머지는 익명으로 읽습니다. 넣은 값은 garam이 바로 봉인하고 다시 보여 주지 않습니다.",
  "pluginRegistries.none": "레지스트리가 아직 없습니다.",
  "pluginRegistries.set": "자격 증명 있음",
  "pluginRegistries.notSet": "익명으로 읽음",
  "pluginRegistries.unread":
    "garam이 플러그인 레지스트리를 읽지 못했거나, 여기서는 그 자격 증명을 두지 않습니다.",
  "pluginRegistries.remove": "자격 증명 지우기",
  "pluginRegistries.removing": "지우는 중…",
  "pluginRegistries.removeLabel": "{host}의 자격 증명 지우기",
  "pluginRegistries.formTitle": "자격 증명 넣기",
  "pluginRegistries.host": "레지스트리 호스트",
  "pluginRegistries.hostHint":
    "플러그인의 OCI 참조에 적힌 그대로 적습니다. 예: ghcr.io, registry.example.com:5000. 이미 있는 자격 증명은 바뀝니다.",
  "pluginRegistries.username": "사용자 이름",
  "pluginRegistries.usernameHint":
    "토큰만 받는 레지스트리는 아무 사용자 이름이나 받습니다.",
  "pluginRegistries.password": "비밀번호 또는 토큰",
  "pluginRegistries.passwordHint":
    "양식과 함께 한 번 보내고, garam은 다시 보여 주지 않습니다.",
  "pluginRegistries.save": "자격 증명 저장",
  "pluginRegistries.saving": "봉인하는 중…",
  "pluginRegistries.saved": "{host}의 자격 증명을 봉인했습니다.",
  "pluginRegistries.invalid":
    "레지스트리 호스트(포트가 있으면 포트까지), 사용자 이름, 비밀번호나 토큰을 넣으세요.",
};
