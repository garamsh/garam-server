import Link from "next/link";

import { CookieTable, LegalPage, Part } from "../../_components/legal-page";
import { EFFECTIVE_DATE } from "../../_components/legal-dates";

/**
 * The text served until `EFFECTIVE_DATE`, word for word: at the page's
 * own address until then, and at `/previous` below it afterwards.
 */
export function OldPrivacyKo({ at }: { at: "" | "/previous" }) {
  return (
    <LegalPage
      lang="ko"
      title="개인정보 처리방침"
      other={{ href: `/privacy${at}`, label: "English", lang: "en" }}
      home="첫 화면으로"
    >
      {at === "/previous" ? (
        <p>
          이전 판입니다.{" "}
          <Link className="underline" href="/privacy/ko">
            지금의 판 보기
          </Link>
        </p>
      ) : (
        <p>
          새 판이 {EFFECTIVE_DATE}부터 시행됩니다.{" "}
          <Link className="underline" href="/privacy/ko/upcoming">
            새 판 보기
          </Link>
        </p>
      )}
      <p>
        garam이 여러분에 대해 무엇을 왜 두고 어떻게 지우는지 적습니다. garam.sh,
        콘솔, garam 서버가 대상입니다.
      </p>

      <Part title="계정">
        <ul className="flex list-disc flex-col gap-2 pl-5">
          <li>
            Google로 로그인하면 garam은 Google에 이름과 이메일 주소를
            요청합니다. 다시 알아보기 위해 Google 계정 ID를, 닉네임으로 이름을
            둡니다. Google이 이름을 주지 않으면 이메일 주소를 닉네임으로 둡니다.
            사진은 읽지 않습니다.
          </li>
          <li>
            Apple로 로그인하면 Apple 계정 ID로 만든 ID를 두고, Apple의 비공개
            중계 주소가 아니면 이메일 주소를 닉네임으로 둡니다.
          </li>
          <li>
            비밀번호 계정은 사용자 이름을 두고, 비밀번호는 Argon2id 해시로만
            둡니다.
          </li>
          <li>
            닉네임, 언어, 알림 설정은 계정에 둡니다. garam 설정에서 바꿉니다.
          </li>
        </ul>
      </Part>

      <Part title="조직과 봇">
        <p>
          garam은 조직마다 그 안에서 만든 것을 둡니다. 구성원과 역할, 그룹, 봇
          기록, 채팅과 메시지, Cowork 페이지, 파일, 일정, 할 일 같은 것입니다.
          조직의 구성원과 봇에게 보여 주려고 garam 데이터베이스에 둡니다.
        </p>
        <p>
          봇은 조직이 연결한 PC나 클러스터에서 돌고, garam 서버에서는 돌지
          않습니다.
        </p>
      </Part>

      <Part title="이메일 초대">
        <p>
          조직 관리자가 이메일로 초대하면 garam은 초대 메일을 메일 서비스에 맡겨
          보내고, 주소는 두지 않고 주소의 해시만 둡니다.
        </p>
        <p>
          Google이나 Apple로 로그인하면 garam은 그쪽이 확인한 이메일 주소의
          해시만 두고 주소는 두지 않습니다. 다른 주소로 보낸 초대를 그 계정이
          받지 못하게 하려는 것입니다. Apple의 비공개 중계 주소는 두지 않고,
          다시 로그인하면 해시를 새로 바꿉니다.
        </p>
        <p>
          주소로 보낸 메일이 영구히 반송되거나 받은 사람이 스팸으로 신고하면
          메일 서비스가 garam에 알리고, garam은 그 주소에 다시 보내지 않도록
          해시를 둡니다.
        </p>
      </Part>

      <Part title="키">
        <p>
          garam은 모델 API 키를 받지 않습니다. 키는 조직의 클러스터에 등록되고,
          garam은 각 키를 이름과 상태로만 압니다.
        </p>
        <p>
          앱 연결의 토큰과 비공개 플러그인 레지스트리의 로그인 정보는 암호화해
          둡니다. garam은 연결이 허락한 봇이 앱을 쓰게 하거나 레지스트리를 읽을
          때만 엽니다.
        </p>
      </Part>

      <Part title="기록">
        <p>
          조직의 감사 기록에는 누가 들어오고 나갔는지와 역할 변경, garam이
          조직의 클러스터와 봇에 발급한 자격 증명, 앱 연결, 누가 누구에게
          메시지를 보냈는지가 남습니다. 메시지 내용은 남기지 않습니다. 감사
          기록을 볼 수 있는 구성원이 읽고, 조직을 지울 때까지 둡니다.
        </p>
        <p>
          초대 없이 비밀번호로 가입하면 가입을 제한하려고 요청한 주소를
          기록합니다. 이 기록은 10분 뒤 효력을 잃고, 다음 가입 때 지워집니다.
        </p>
      </Part>

      <Part title="쿠키">
        <p>garam은 광고나 분석 쿠키를 쓰지 않습니다.</p>
        <CookieTable
          head={["쿠키", "용도", "보관"]}
          rows={[
            [
              "garam_session",
              "로그인 상태 유지",
              "로그아웃하거나 만료될 때까지",
            ],
            [
              "garam_sign_in, garam_oauth_state, garam_oauth_verifier, garam_oauth_nickname",
              "로그인 한 번을 마침",
              "10분",
            ],
            ["garam-locale", "고른 언어", "1년"],
            ["garam-tz", "시각을 보여 줄 시간대", "1년"],
          ]}
        />
      </Part>

      <Part title="지우기">
        <ul className="flex list-disc flex-col gap-2 pl-5">
          <li>로그아웃하면 세션이 지워집니다.</li>
          <li>조직에서 나가거나 내보내지면 구성원 자격이 지워집니다.</li>
          <li>
            소유자가 조직을 지우면 garam이 그 조직에 대해 둔 모든 것이 감사
            기록까지 함께 지워집니다.
          </li>
          <li>쿠키는 브라우저에서 지우면 지워집니다.</li>
        </ul>
      </Part>

      <p>
        garam이 무엇인지는{" "}
        <Link className="underline" href={`/terms/ko${at}`}>
          서비스 약관
        </Link>
        에 적었습니다.
      </p>
    </LegalPage>
  );
}
