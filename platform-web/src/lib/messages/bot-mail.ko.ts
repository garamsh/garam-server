// The words of a bot's mail, in Korean: a record of every English word,
// so one missing here fails the type check.
import type { botMailEn } from "./bot-mail.en";

export const botMailKo: Record<keyof typeof botMailEn, string> = {
  "botMail.title": "메일",
  "botMail.unread": "이 봇의 메일 설정을 읽지 못했습니다. 다시 시도해 주세요.",
  "botMail.on": "켜짐",
  "botMail.off": "꺼짐",
  "botMail.noDomain": "봇 메일에 쓸 수 있는 도메인이 없습니다.",
  "botMail.openConnectors": "커넥터 열기",
  "botMail.askAdmin": "관리자가 회사 도메인을 연결하면 켤 수 있습니다.",
  "botMail.name": "주소 이름",
  "botMail.domain": "도메인",
  "botMail.address": "주소",
  "botMail.nameHint": "영어 소문자, 숫자, 점, 붙임표",
  "botMail.addressDown":
    "{address}은(는) 지금 쓸 수 없습니다. 도메인을 뺐을 때만 봇에게 다른 주소를 주세요.",
  "botMail.sending": "보내기",
  "botMail.alwaysAsks":
    "외부에서 온 메일로 시작한 일은 다른 사람에게 보내거나, 답장 주소가 보낸 주소와 다르거나, 첨부를 보낼 때 항상 묻습니다.",
  "botMail.asked": "메일을 보내도 되는지 {name} 님에게 묻습니다.",
  "botMail.nobody":
    "물음을 받을 사람이 없어 메일을 켤 수 없습니다. 물음을 받을 사람을 먼저 고르세요.",
  "botMail.nobodyReads": "이 메일을 맡은 사람이 없습니다.",
  "botMail.readers": "함께 볼 사람",
  "botMail.onlyOne": "{name} 님만 봅니다",
  "botMail.noReaders": "없음",
  "botMail.addReader": "함께 볼 사람 추가",
  "botMail.add": "추가",
  "botMail.removeReader": "{name} 빼기",
  "botMail.search": "사람이나 팀 찾기",
  "botMail.noneFound": "찾은 사람이나 팀이 없습니다",
  "botMail.people": "사람",
  "botMail.teams": "팀",
  "botMail.choicesUnread":
    "추가할 수 있는 사람을 읽지 못했습니다. 다시 시도해 주세요.",
  "botMail.whenOff":
    "꺼져 있는 동안 새로 온 메일은 남지 않고 봇이 메일을 보내지도 않습니다. 전에 온 메일은 남습니다.",
  "botMail.problem.changed":
    "다른 사람이 이 설정을 바꿨습니다. 새로 고친 뒤 다시 바꿔 주세요.",
  "botMail.problem.name":
    "영어 소문자, 숫자, 점, 붙임표로 40자까지 쓰세요. 점은 처음과 끝에 오거나 이어질 수 없습니다.",
  "botMail.problem.nameReserved":
    "쓸 수 없게 정해 둔 이름입니다. 다른 이름을 골라 주세요.",
  "botMail.problem.nameUsed": "이미 쓴 이름입니다. 다른 이름을 골라 주세요.",
  "botMail.problem.keepsAddress":
    "도메인이 되살아날 수 있는 동안 봇은 {address}을(를) 그대로 씁니다. 커넥터에서 도메인의 레코드를 확인하세요.",
  "botMail.problem.addressNeeded": "봇에게 주소를 주세요.",
  "botMail.problem.domain":
    "이 도메인은 지금 메일을 받을 수 없습니다. 다른 도메인을 고르거나 커넥터에서 레코드를 확인하세요.",
  "botMail.problem.nobody": "먼저 이 봇의 물음을 받을 사람을 고르세요.",
  "botMail.problem.reader":
    "목록에 나갔거나 정지된 사람이 있습니다. 그 사람을 빼고 다시 저장하세요.",
  "botMail.unowned.title": "맡은 사람이 없는 메일",
  "botMail.unowned.subject": "맡은 사람이 없는 메일",
  "botMail.unowned.hint":
    "맡던 사람이 나갔습니다. 맡을 사람을 고를 때까지 아무도 이 메일을 보지 못합니다.",
  "botMail.unowned.choose": "사람 고르기",
  "botMail.unowned.chooseFor": "{name}의 메일을 맡을 사람",
};
