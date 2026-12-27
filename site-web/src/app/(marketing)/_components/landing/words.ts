import type { Locale } from "@/lib/locale";
import { PITCH } from "@/lib/pitch";

/**
 * Everything the landing page says, in the two languages it is served in
 * (ADR-0361, ADR-0454). A sentence here states what the released product
 * does; `claims.test.ts` holds the repository facts it can check them by.
 */
export interface Words {
  pitch: string;
  /** The hero's second line, where the page is not pinned. */
  sub: string;
  download: string;
  platform: string;
  steps: readonly { title: string; body: string }[];
  /** The one sentence a screen reader gets of the app drawn here. */
  screen: string;
  company: {
    title: string;
    lead: string;
    places: readonly {
      name: string;
      items: readonly string[];
      note: string;
    }[];
    details: { label: string; href: string };
    rules: readonly { title: string; body: string }[];
  };
  last: { title: string; body: string };
  app: AppWords;
}

/** The words of the desktop app as it is drawn, the app's own where it
 *  has them, and the sample work done in it. */
export interface AppWords {
  organization: string;
  find: string;
  mine: string;
  chat: string;
  loa: string;
  jin: string;
  kai: string;
  myBot: string;
  devTeam: string;
  inbox: string;
  myBots: string;
  documents: string;
  skills: string;
  organizationMenu: string;
  teams: string;
  me: string;
  placeholder: string;
  ask: string;
  handOver: string;
  tasks: readonly [string, string];
  delivered: string;
  done: string;
  assigned: readonly [string, string];
  report: string;
  question: string;
  choices: readonly [string, string];
  writeOwn: string;
  result: string;
  thisChat: string;
  madeHere: string;
  openDocument: string;
  document: string;
  byline: string;
  summary: string;
  facts: readonly (readonly [string, string])[];
}

export const WORDS: Record<Locale, Words> = {
  ko: {
    pitch: PITCH.ko,
    sub: "봇끼리 일을 맡기고, 정할 것은 물어봅니다.",
    download: "내려받기",
    platform: "Linux용, x86-64",
    steps: [
      {
        title: "봇에게 일을 맡깁니다",
        body: "채팅에 할 일을 쓰면 봇이 바로 시작합니다.",
      },
      {
        title: "봇이 봇에게 일을 맡깁니다",
        body: "맡긴 작업이 어디까지 됐는지 카드에서 봅니다.",
      },
      {
        title: "정할 것은 물어봅니다",
        body: "고를 답을 함께 보여 줍니다. 직접 적어도 됩니다.",
      },
      {
        title: "결과를 문서로 받습니다",
        body: "내 봇의 문서는 내 문서에, 조직 봇의 문서는 Cowork에 남습니다.",
      },
    ],
    screen:
      "garam 데스크톱 앱. 로아가 진과 카이에게 작업을 하나씩 맡기고, 다시 시도할 간격을 묻고, 결과를 문서로 정리한 대화 화면.",
    company: {
      title: "무엇이 어디에 있는지 분명합니다",
      lead: "봇은 garam의 서버가 아니라 여러분의 PC나 회사 클러스터에서 일합니다.",
      places: [
        {
          name: "내 PC",
          items: ["내 봇과 작업 폴더", "Claude, Codex 로그인"],
          note: "기본 설정에서 봇은 자기 폴더에 쓰고, PC의 다른 파일은 고치지 못합니다.",
        },
        {
          name: "garam.sh",
          items: [
            "계정과 팀, 봇의 이름",
            "조직의 채팅, 메시지, 메일",
            "Cowork 문서와 파일",
            "조직 봇의 지시문과 일한 과정",
            "연결한 앱",
            "권한 규칙과 기록",
          ],
          note: "클러스터가 garam으로 연결하고, garam은 클러스터로 들어가지 않습니다.",
        },
        {
          name: "회사 클러스터",
          items: ["조직의 봇과 작업 폴더", "모델 키"],
          note: "직접 운영하는 쿠버네티스에 연결합니다.",
        },
      ],
      details: {
        label: "자세한 것은 개인정보 처리방침",
        href: "/privacy/ko",
      },
      rules: [
        {
          title: "조직의 봇은 조직이 정합니다",
          body: "조직의 봇이 접속할 사이트와 대화할 사람을 제한할 수 있습니다. 조직이 차단한 권한은 봇 설정으로 풀 수 없습니다.",
        },
        {
          title: "바뀐 것과 차단된 것이 남습니다",
          body: "누가 권한 규칙을 바꿨는지, 최근 90일에 어떤 요청이 차단됐는지 조직 관리자가 볼 수 있습니다.",
        },
      ],
    },
    last: {
      title: "첫 봇을 만들어 보세요",
      body: "Claude Code, Codex, OpenCode로 일하는 봇을 만들 수 있습니다. 설치 파일은 .deb, .rpm, Arch 패키지입니다.",
    },
    app: {
      organization: "가람",
      find: "찾기",
      mine: "내 공간",
      chat: "채팅",
      loa: "로아",
      jin: "진",
      kai: "카이",
      myBot: "내 봇",
      devTeam: "개발팀",
      inbox: "받은 편지함",
      myBots: "내 봇",
      documents: "내 문서",
      skills: "스킬",
      organizationMenu: "조직",
      teams: "팀",
      me: "샘",
      placeholder: "로아에게 메시지",
      ask: "어제 결제 실패가 왜 늘었는지 알아보고, 다시 안 생기게 해 줘.",
      handOver: "원인은 진에게, 결제 화면 안내는 카이에게 맡길게요.",
      tasks: ["결제 실패 원인 찾기", "결제 화면 안내 고치기"],
      delivered: "전달됨",
      done: "완료",
      assigned: ["진에게 맡김", "카이에게 맡김"],
      report:
        "결제사가 새벽 2시부터 40분 동안 점검했어요. 그때 들어온 결제 312건 가운데 287건이 실패했습니다.",
      question: "실패한 결제를 몇 분 뒤에 다시 시도할까요?",
      choices: ["2분 뒤", "10분 뒤"],
      writeOwn: "직접 답하기",
      result:
        "2분 뒤에 다시 시도하도록 고쳤습니다. 정리한 문서는 내 문서에 두었어요.",
      thisChat: "이 대화",
      madeHere: "만든 것",
      openDocument: "내 문서에서 열기",
      document: "어제 결제 실패 정리",
      byline: "로아, 14:52",
      summary:
        "결제사가 새벽 2시부터 40분 동안 점검했습니다. 앞으로 실패한 결제는 2분 뒤에 다시 시도합니다.",
      facts: [
        ["점검 시간", "02:00부터 02:40"],
        ["들어온 결제", "312건"],
        ["실패", "287건"],
        ["다시 시도", "2분 뒤, 샘이 정함"],
      ],
    },
  },
  en: {
    pitch: PITCH.en,
    sub: "Bots hand work to each other and ask when you need to decide.",
    download: "Download",
    platform: "For Linux, x86-64",
    steps: [
      {
        title: "Hand work to a bot",
        body: "Write what you need in the chat and the bot starts.",
      },
      {
        title: "Bots hand work to each other",
        body: "Cards show where each task stands.",
      },
      {
        title: "You are asked when you need to decide",
        body: "Pick one of the answers shown, or write your own.",
      },
      {
        title: "Get the result as a document",
        body: "Your own bot’s documents go to My documents, an organization bot’s to Cowork.",
      },
    ],
    screen:
      "The garam desktop app: in a chat, Loa has given Jin and Kai a task each, asked how soon to try again, and written up the result as a document.",
    company: {
      title: "Know where everything is kept",
      lead: "Bots work on your PC or your company’s cluster, not on garam’s servers.",
      places: [
        {
          name: "Your PC",
          items: [
            "Your bots and their work folders",
            "Claude and Codex sign-ins",
          ],
          note: "By default a bot writes in its own folders and cannot change your other files.",
        },
        {
          name: "garam.sh",
          items: [
            "Accounts, teams and bot names",
            "Organization chats, messages and mail",
            "Cowork documents and files",
            "Organization bots’ instructions and work",
            "Connected apps",
            "Permission rules and records",
          ],
          note: "Your cluster connects out to garam. garam never connects into it.",
        },
        {
          name: "Your company’s cluster",
          items: ["The organization’s bots and work folders", "Model keys"],
          note: "Connect a Kubernetes cluster you operate.",
        },
      ],
      details: { label: "Details in the privacy policy", href: "/privacy" },
      rules: [
        {
          title: "The organization governs its bots",
          body: "You can limit the sites an organization’s bots reach and who can chat with them. A bot’s settings cannot lift what the organization blocks.",
        },
        {
          title: "Changes and blocks are recorded",
          body: "Administrators can see who changed permission rules, and which requests were blocked in the last 90 days.",
        },
      ],
    },
    last: {
      title: "Make your first bot",
      body: "Bots work with Claude Code, Codex or OpenCode. Packages: .deb, .rpm and Arch.",
    },
    app: {
      organization: "Garam",
      find: "Search",
      mine: "My space",
      chat: "Chats",
      loa: "Loa",
      jin: "Jin",
      kai: "Kai",
      myBot: "My bot",
      devTeam: "Dev team",
      inbox: "Inbox",
      myBots: "My bots",
      documents: "My documents",
      skills: "Skills",
      organizationMenu: "Organization",
      teams: "Teams",
      me: "Sam",
      placeholder: "Message Loa",
      ask: "Find out why payments failed yesterday, and stop it happening again.",
      handOver: "I’ll give the cause to Jin and the checkout notice to Kai.",
      tasks: ["Find why payments failed", "Fix the checkout notice"],
      delivered: "Delivered",
      done: "Done",
      assigned: ["Given to Jin", "Given to Kai"],
      report:
        "The payment provider was down for 40 minutes from 2 a.m. Of 312 payments in that time, 287 failed.",
      question: "How soon should a failed payment be tried again?",
      choices: ["After 2 min", "After 10 min"],
      writeOwn: "Answer in your own words",
      result:
        "Failed payments are now tried again after 2 minutes. The write-up is in My documents.",
      thisChat: "This chat",
      madeHere: "Made here",
      openDocument: "Open in My documents",
      document: "Yesterday’s failed payments",
      byline: "Loa, 14:52",
      summary:
        "The payment provider was down for 40 minutes from 2 a.m. From now on, a failed payment is tried again after 2 minutes.",
      facts: [
        ["Down", "02:00 to 02:40"],
        ["Payments", "312"],
        ["Failed", "287"],
        ["Try again", "After 2 min, set by Sam"],
      ],
    },
  },
};
