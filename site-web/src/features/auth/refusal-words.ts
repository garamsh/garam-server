import {
  PASSWORD_MAX_BYTES,
  PASSWORD_MIN_LENGTH,
  PASSWORD_REFUSED,
  USERNAME_MAX_LENGTH,
} from "@garam/platform-sdk-ts/password-credentials";
import { REFUSAL_COPY, refusalCopy } from "@garam/platform-sdk-ts/refusal-copy";

import type { Locale } from "@/lib/locale";

import { AUTH_WORDS } from "./words";

/** The sentence a form says when its fields did not reach the action. */
export const FORM_INCOMPLETE = "The form did not arrive complete.";

/** What a refusal read by its reason alone needs beside it. */
const REFUSED = { status: 400, kind: "", message: "" };

/**
 * The Korean for each sentence the sign-in and register forms can show
 * (ADR-0361), keyed by the English the platform SDK and the actions
 * write. The keys are read from the SDK's own constants where it
 * exports them, so a bound it moves moves here too; a sentence with no
 * entry is shown as written.
 */
const KOREAN = new Map<string, string>([
  [AUTH_WORDS.en.ageUnconfirmed, AUTH_WORDS.ko.ageUnconfirmed],
  [AUTH_WORDS.en.emailPasswordRefused, AUTH_WORDS.ko.emailPasswordRefused],
  [FORM_INCOMPLETE, "양식이 다 전달되지 않았습니다. 다시 시도하세요."],
  [PASSWORD_REFUSED, "사용자 이름이나 비밀번호가 맞지 않습니다."],
  ["Choose the username the account is to have.", "사용자 이름을 정하세요."],
  [
    "A username holds only lowercase letters, digits and hyphens.",
    "사용자 이름에는 영문 소문자, 숫자, 하이픈만 쓸 수 있습니다.",
  ],
  [
    `A password holds at least ${PASSWORD_MIN_LENGTH} characters.`,
    `비밀번호는 ${PASSWORD_MIN_LENGTH}자 이상이어야 합니다.`,
  ],
  [
    `A password holds at most ${PASSWORD_MAX_BYTES} bytes.`,
    `비밀번호는 ${PASSWORD_MAX_BYTES}바이트를 넘을 수 없습니다.`,
  ],
  [
    "That username is taken. Choose another one.",
    "이미 쓰는 사용자 이름입니다. 다른 이름을 고르세요.",
  ],
  [
    "This invitation link isn't valid. Check that you opened the whole link, or ask for a new invitation.",
    "올바른 초대 링크가 아닙니다. 링크 전체를 열었는지 확인하거나 새 초대를 요청하세요.",
  ],
  [
    "This invitation can no longer be used: it was already accepted or it has expired. Ask an admin of the organization for a new one.",
    "이 초대는 이미 쓰였거나 만료되었습니다. 조직 관리자에게 새 초대를 요청하세요.",
  ],
  [
    refusalCopy(
      { ...REFUSED, reason: "mail_unconfigured" },
      "requestEmailCode",
    ),
    "여기서는 메일을 보내지 않아 이메일로 계정을 만들 수 없습니다.",
  ],
  [
    refusalCopy({ ...REFUSED, reason: "mail_failed" }, "requestEmailCode"),
    "메일을 보내지 못했습니다. 잠시 뒤 다시 시도하세요.",
  ],
  [
    refusalCopy({ ...REFUSED, reason: "email_required" }),
    "이메일, Google, Apple 가운데 하나로 가입해 주세요.",
  ],
  [
    refusalCopy(
      { ...REFUSED, reason: "way_added_recently" },
      "verifyEmailCode",
    ),
    "이 이메일은 연결한 지 7일이 지나야 비밀번호를 바꿀 수 있습니다. 아이디와 지금 비밀번호로 로그인하세요.",
  ],
  [
    REFUSAL_COPY.tooManyRequests,
    "요청이 너무 많습니다. 잠시 뒤 다시 시도하세요.",
  ],
  [
    REFUSAL_COPY.unreachable,
    "지금은 garam에 연결할 수 없습니다. 잠시 뒤 다시 시도하세요.",
  ],
]);

/** A username's length refusal, whose count is the one typed. */
const USERNAME_TOO_LONG = new RegExp(
  `^A username holds at most ${USERNAME_MAX_LENGTH} characters; this one holds (\\d+)\\.$`,
  "u",
);

/** `message` as a page served in `locale` says it. */
export function refusalIn(locale: Locale, message: string): string {
  if (locale === "en") return message;
  const tooLong = USERNAME_TOO_LONG.exec(message);
  if (tooLong !== null) {
    return `사용자 이름은 ${USERNAME_MAX_LENGTH}자까지입니다. 지금 ${tooLong[1]}자입니다.`;
  }
  return KOREAN.get(message) ?? message;
}
