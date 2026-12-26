import Link from "next/link";

import { LegalPage, List, Part } from "../../_components/legal-page";
import { EFFECTIVE_DATE } from "../../_components/legal-dates";

/** `/terms` in Korean: the same facts, part for part. */
export function NewTermsKo({ at }: { at: "" | "/upcoming" }) {
  const upcoming = at === "/upcoming";
  return (
    <LegalPage
      lang="ko"
      title="서비스 약관"
      other={{ href: `/terms${at}`, label: "English", lang: "en" }}
      home="첫 화면으로"
    >
      {upcoming ? (
        <p>
          시행 예정: {EFFECTIVE_DATE}.{" "}
          <Link className="underline" href="/terms/ko">
            지금의 판 보기
          </Link>
        </p>
      ) : (
        <p>시행일: {EFFECTIVE_DATE}</p>
      )}
      <p>
        garam은 PC에서 봇을 만들고 조직에서 봇과 함께 일하는 곳입니다.
        가람(개인사업자)이 운영합니다.
      </p>

      <Part title="계정">
        <List>
          <li>만 14세 이상이어야 합니다.</li>
          <li>
            이메일 주소로 계정을 만들거나, Google로 처음 로그인하면 계정이
            만들어집니다. 전에 사용자 이름으로 만든 계정은 그대로 로그인합니다.
          </li>
        </List>
      </Part>

      <Part title="계정 삭제">
        <List>
          <li>
            설정에서 언제든 계정을 삭제할 수 있습니다. 7일 뒤에 지워지며, 그
            전에 다시 로그인해 &ldquo;계정 유지&rdquo;를 누르면 취소됩니다.
          </li>
          <li>조직에 쓴 글은 내 이름 없이 조직에 남습니다.</li>
          <li>
            내가 유일한 소유자인 조직이 있으면 먼저 소유권을 넘기거나 조직을
            삭제해야 합니다.
          </li>
          <li>삭제한 정보는 백업에 최대 70일 더 남습니다.</li>
        </List>
      </Part>

      <Part title="조직">
        <p>
          조직에는 그 조직의 초대로만 들어갑니다. 구성원은 조직에서 나갈 수
          있습니다. 소유자는 조직을 지울 수 있고, 그러면 garam이 그 조직에 대해
          둔 것도 지워집니다.
        </p>
      </Part>

      <Part title="봇">
        <p>
          봇은 내 PC나 조직이 연결한 PC, 클러스터에서 돌고 garam 서버에서는 돌지
          않습니다. 봇이 쓰는 모델 API 키도 그곳에 등록됩니다.
        </p>
      </Part>

      <Part title="만든 것">
        <p>여러분과 여러분의 봇이 만든 것은 여러분의 것입니다.</p>
      </Part>

      <Part title="남용">
        <p>
          피싱, 악성코드, 그 밖의 남용에 garam을 쓰면 안 됩니다. garam은 그런
          계정을 멈출 수 있습니다. garam.run은 사용자와 봇이 게시한 것을 보여
          줍니다. 그곳의 남용은{" "}
          <Link className="underline" href="/abuse">
            여기에 신고
          </Link>
          합니다.
        </p>
      </Part>

      <Part title="약관이 바뀔 때">
        <p>
          바뀌면 시행 7일 전에 garam 안의 알림과 이 페이지 맨 위에서 알립니다.
          여러분에게 불리한 변경은 30일 전에 알립니다.
        </p>
      </Part>

      <Part title="적용하는 법과 문의">
        <p>
          이 약관에는 대한민국 법이 적용됩니다. garam은 법이 허용하는 만큼 있는
          그대로 제공하며, 다툼은 민사소송법에 따른 법원에서 다룹니다. 문의:{" "}
          <a className="underline" href="mailto:support@garam.sh">
            support@garam.sh
          </a>
        </p>
      </Part>

      <Part title="바뀐 이력">
        <List>
          <li>
            {EFFECTIVE_DATE}: {upcoming ? "시행 예정인 판." : "지금의 판."}
          </li>
          <li>
            {upcoming ? "지금은: " : "그 전: "}
            <Link
              className="underline"
              href={upcoming ? "/terms/ko" : "/terms/ko/previous"}
            >
              {upcoming ? "지금의 판 보기" : "이전 판 보기"}
            </Link>
          </li>
        </List>
      </Part>

      <p>
        garam이 여러분에 대해 두는 것은{" "}
        <Link className="underline" href={`/privacy/ko${at}`}>
          개인정보 처리방침
        </Link>
        에 적었습니다.
      </p>
    </LegalPage>
  );
}
