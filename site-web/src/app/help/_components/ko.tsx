import { LegalPage, List, Part } from "../../_components/legal-page";

import { MAC } from "./mac";
import { Topic } from "./topic";

/** `/help/ko`. The app opens it at a heading, so an id is not renamed. */
export function HelpKo() {
  return (
    <LegalPage
      lang="ko"
      title="도움말"
      other={{ href: "/help", label: "English", lang: "en" }}
      home="첫 화면으로"
    >
      <p>garam을 쓰다가 막혔을 때 해 볼 것을 적었습니다.</p>
      <nav aria-label="이 페이지의 내용">
        <List>
          <li>
            <a className="underline" href="#ai-download">
              {MAC ? "AI 받기가 안 될 때" : "AI 프로그램이 없거나 오래됐을 때"}
            </a>
          </li>
          <li>
            <a className="underline" href="#ai-sign-in">
              AI 로그인이 안 될 때
            </a>
          </li>
          <li>
            <a className="underline" href="#bot-not-answering">
              봇이 답하지 않을 때
            </a>
          </li>
          <li>
            <a className="underline" href="#contact">
              문의하는 곳
            </a>
          </li>
        </List>
      </nav>
      <Part
        id="ai-download"
        title={MAC ? "AI 받기가 안 될 때" : "AI 프로그램이 없거나 오래됐을 때"}
      >
        <p>
          봇은 Claude Code나 Codex 같은 AI 프로그램으로 일합니다. 이 프로그램이
          컴퓨터에 없거나 오래되면 봇이 일할 수 없습니다.
        </p>
        <Topic id="ai-download-missing">“이 PC에 Claude Code가 없습니다”</Topic>
        <p>
          리눅스에서는 앱에 나온 명령을 복사해 터미널에서 실행한 뒤, 앱에서{" "}
          <strong className="font-semibold">다시 확인</strong>을 누르세요.
          Codex도 같습니다. 명령은{" "}
          <strong className="font-semibold">설정</strong>의{" "}
          <strong className="font-semibold">AI 계정</strong>에서도 볼 수
          있습니다.
        </p>
        <Topic id="ai-download-old">“Claude Code 업데이트가 필요합니다”</Topic>
        <p>
          채팅에 이 글이 나오면 터미널에서{" "}
          <code className="font-mono">claude update</code>를 실행하세요. 끝나면
          봇이 이어서 답합니다.
        </p>
        {MAC && (
          <>
            <Topic id="ai-download-offline">
              “인터넷에 연결할 수 없습니다”
            </Topic>
            <p>
              Mac이 인터넷에 연결되어 있는지 확인하고{" "}
              <strong className="font-semibold">다시 시도</strong>를 누르세요.
              다른 사이트는 열리는데 받기만 안 되면, 회사나 학교의 네트워크가
              막고 있을 수 있습니다. 다른 네트워크에서 다시 해 보세요.
            </p>
            <Topic id="ai-download-room">“디스크에 빈 자리가 모자랍니다”</Topic>
            <p>
              앱에 나온 크기만큼 디스크를 비운 뒤{" "}
              <strong className="font-semibold">다시 시도</strong>를 누르세요.
            </p>
            <Topic id="ai-download-unverified">
              “받은 파일을 확인하지 못해 지웠습니다”
            </Topic>
            <p>
              garam은 받은 파일이 만든 곳의 것과 같은지 확인하고, 다르면 쓰지
              않고 지웁니다. 받는 도중에 파일이 손상되어도 이렇게 나옵니다.{" "}
              <strong className="font-semibold">다시 시도</strong>를 누르고, 또
              같으면 다른 네트워크에서 해 보세요. 그래도 안 되면{" "}
              <a className="underline" href="#contact">
                문의해 주세요
              </a>
              .
            </p>
          </>
        )}
      </Part>
      <Part id="ai-sign-in" title="AI 로그인이 안 될 때">
        <p>
          AI 계정은 <strong className="font-semibold">설정</strong>의{" "}
          <strong className="font-semibold">AI 계정</strong>에서 로그인합니다.
          garam 계정과는 다른, Claude나 ChatGPT의 계정입니다.
        </p>
        <Topic id="ai-sign-in-browser">브라우저가 열리지 않을 때</Topic>
        <p>
          로그인을 누른 자리에서{" "}
          <strong className="font-semibold">브라우저 다시 열기</strong>를
          누르세요. 봇을 만드는 화면에서는{" "}
          <strong className="font-semibold">로그인 페이지 다시 열기</strong>라고
          나올 수 있습니다.
        </p>
        <Topic id="ai-sign-in-code">“코드가 맞지 않습니다”</Topic>
        <p>
          Claude는 브라우저에서 로그인하면 코드를 보여 줍니다.{" "}
          <strong className="font-semibold">브라우저 다시 열기</strong>나{" "}
          <strong className="font-semibold">로그인 페이지 다시 열기</strong>를
          눌러 새 코드를 받고, 처음부터 끝까지 복사해 앱에 붙여넣으세요. 10분이
          지나면 로그인을 처음부터 다시 해야 합니다.
        </p>
        <Topic id="ai-sign-in-codex">Codex 로그인이 끝나지 않을 때</Topic>
        <p>
          브라우저에서 로그인했는데 앱이 그대로면{" "}
          <strong className="font-semibold">안 되면 코드로 로그인</strong>을
          누르세요.
        </p>
        <Topic id="ai-sign-in-again">다시 로그인하라고 나올 때</Topic>
        <p>
          로그인이 만료된 것입니다.{" "}
          <strong className="font-semibold">설정</strong>의{" "}
          <strong className="font-semibold">AI 계정</strong>에서 그 계정의{" "}
          <strong className="font-semibold">로그인</strong>을 누르세요.
        </p>
      </Part>
      <Part id="bot-not-answering" title="봇이 답하지 않을 때">
        <p>
          내 봇은 내 컴퓨터에서 일합니다. 컴퓨터가 켜져 있고 인터넷에 연결되어
          있는지 먼저 확인하세요. 그다음{" "}
          <strong className="font-semibold">내 봇</strong>에서 봇의 상태를
          보세요.
        </p>
        <Topic id="bot-service-off">“이 PC의 봇 서비스가 꺼져 있습니다”</Topic>
        <p>
          <strong className="font-semibold">다시 켜기</strong>를 누르세요.
          그동안 보낸 메시지는 사라지지 않고 기다립니다.
        </p>
        <Topic id="bot-paused">“일시 중지됨”</Topic>
        <p>
          <strong className="font-semibold">내 봇</strong>에서 그 봇의{" "}
          <strong className="font-semibold">…</strong>를 누르고{" "}
          <strong className="font-semibold">시작</strong>을 누르세요. 그동안
          채팅에서 보낸 메시지는 봇이 이어서 봅니다.
        </p>
        <Topic id="bot-limit">“사용 한도를 다 써서 기다리고 있습니다”</Topic>
        <p>
          AI 계정에서 쓸 수 있는 양을 다 쓴 것입니다. 앱에 나온 시각이 되면 봇이
          다시 일합니다. 이미 추가한 다른 계정이 있으면{" "}
          <strong className="font-semibold">설정</strong>의{" "}
          <strong className="font-semibold">AI 계정</strong>에서 바꿔 쓸 수
          있습니다.
        </p>
        <Topic id="bot-sign-in">AI 로그인이 필요하다고 나올 때</Topic>
        <p>
          <a className="underline" href="#ai-sign-in">
            AI 로그인이 안 될 때
          </a>
          를 보세요.
        </p>
        <Topic id="bot-failed-answer">“답하지 못했습니다”</Topic>
        <p>
          그 메시지의 <strong className="font-semibold">다시 보내기</strong>를
          누르세요. 버튼이 없으면 메시지를 새로 보내세요.
        </p>
        <Topic id="bot-stuck">“응답 없음”이나 “시작하지 못함”</Topic>
        <p>
          다시 시작하면 봇은 하던 일을 처음부터 다시 하고, 아직 저장하지 않은
          것은 사라집니다. 괜찮으면 봇의 설정에서{" "}
          <strong className="font-semibold">다시 시작…</strong>을 누르세요.
          그래도 안 되면{" "}
          <a className="underline" href="#contact">
            문의해 주세요
          </a>
          .
        </p>
        <Topic id="bot-organization">조직의 봇이 답하지 않을 때</Topic>
        <p>
          조직의 봇은 맡은 구성원의 컴퓨터나 조직의 서버에서 일합니다. 그 봇을
          맡은 구성원이나 조직의 관리자에게 알려 주세요.
        </p>
      </Part>
      <Part id="contact" title="문의하는 곳">
        <p>
          여기 적힌 대로 해도 안 되면{" "}
          <a className="underline" href="mailto:support@garam.sh">
            support@garam.sh
          </a>
          로 메일을 보내 주세요. 다음을 함께 적어 주시면 더 빨리 찾을 수
          있습니다.
        </p>
        <List>
          <li>하려던 일과 그때 일어난 일</li>
          <li>화면에 나온 글 그대로, 또는 화면 사진</li>
          <li>컴퓨터의 운영체제와 버전</li>
          <li>
            garam의 버전(<strong className="font-semibold">설정</strong>의{" "}
            <strong className="font-semibold">이 컴퓨터</strong>에 보이면)
          </li>
        </List>
        <p>
          비밀번호, 로그인 코드, API 키는 보내지 마세요. 화면 사진에 보이면 가려
          주세요.
        </p>
      </Part>
    </LegalPage>
  );
}
