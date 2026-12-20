// What a person reads when a hosted operator's control service refuses a
// call or cannot be reached, in Korean. Merged into `ko` in ko.ts.
export const controlKo = {
  "control.unavailable":
    "제어 서비스를 사용할 수 없어 제어 기능이 꺼져 있습니다. 그룹, 구성원, 에이전트에는 영향이 없습니다.",
  "control.refused":
    "제어 서비스가 이 요청을 거부했습니다. 다시 시도하세요. 계속 거부되면 관리자에게 운영자 페이지를 확인해 달라고 요청하세요.",
  "control.unanswered":
    "{name}의 제어 서비스가 응답하지 않아, 이 서비스가 관리하는 운영자에 대한 보고를 확인하지 못했습니다.",
  "control.unreadable":
    "제어 서비스가 합의된 규약에 맞지 않는 응답을 보냈습니다.",
  "control.kind.invalid_api_key_ref":
    "API 키 참조는 secret-name/key 형식으로 씁니다. 키를 담은 Secret의 이름, 슬래시, 그 안의 키 순서입니다. 참조를 고쳐 다시 시도하세요.",
  "control.kind.embedding_required":
    "이 모델에는 임베딩 엔드포인트가 필요합니다. 임베딩의 기본 URL과 모델 이름을 입력한 뒤 다시 시도하세요.",
  "control.kind.embedding_immutable":
    "에이전트의 임베딩 엔드포인트는 한 번 정하면 바꾸거나 없앨 수 없습니다. 지금의 기본 URL과 모델 이름을 그대로 두세요.",
  "control.status.400":
    "제어 서비스가 콘솔이 보낸 요청을 읽지 못했습니다. 페이지를 새로고침하고 다시 시도하세요.",
  "control.status.401":
    "제어 서비스가 이 요청에 대한 garam의 권한을 받아들이지 않았습니다. 잠시 후 다시 시도하세요.",
  "control.status.403":
    "제어 서비스가 이 요청을 거부했습니다. garam이 이 작업을 허용하지 않게 되었거나 운영자의 위임이 이 작업을 포함하지 않게 되었습니다. 페이지를 새로고침해 지금 할 수 있는 일을 확인하세요.",
  "control.status.404":
    "제어 서비스에 이 조직에 대해 찾는 항목이 없습니다. 페이지를 새로고침해 지금 있는 항목을 확인하세요.",
  "control.status.409":
    "제어 서비스에 이와 비슷하지만 다른 요청이 이미 있습니다. 페이지를 새로고침하고 다시 시도하세요.",
  "control.create.embedding_required":
    "이 템플릿 버전은 임베딩 엔드포인트 없이 모델을 지정해서 이 버전으로는 에이전트를 시작할 수 없습니다. 엔드포인트를 지정한 버전을 게시한 뒤, 그 버전으로 에이전트를 만드세요.",
  "control.create.invalid_api_key_ref":
    "이 템플릿 버전의 API 키 참조가 secret-name/key 형식이 아니어서 이 버전으로는 에이전트를 시작할 수 없습니다. 참조를 고친 버전을 게시한 뒤, 그 버전으로 에이전트를 만드세요.",
  "control.create.403":
    "garam이 해당 컨트롤러에 에이전트를 만드는 것을 허용하지 않았습니다. 다른 컨트롤러를 고르거나 조직 관리자에게 운영자의 위임을 확인해 달라고 요청하세요.",
  "control.create.404":
    "해당 템플릿 버전이나 프로필이 더 이상 게시되어 있지 않습니다. 페이지를 새로고침하고 게시된 것 중에서 고르세요.",
  "control.create.409":
    "제어 서비스에 이 요청과 충돌하는 에이전트나 요청이 있습니다. 페이지를 새로고침하세요. 이미 만들어진 에이전트는 목록에 나옵니다.",
  "control.publish.400":
    "제어 서비스가 이 버전을 읽지 못했습니다. 모든 항목을 확인한 뒤 다시 게시하세요.",
  "control.publish.404":
    "해당 프로필 버전이 게시되어 있지 않습니다. 프로필의 이름과 버전을 게시된 프로필과 비교해 확인하세요.",
  "control.publish.409":
    "제어 서비스에 이미 기록된 게시와 충돌합니다. 다시 게시하세요.",
  "control.templateRead.404":
    "해당 템플릿 버전은 더 이상 여기에 게시되어 있지 않습니다. 페이지를 새로고침해 지금 있는 것을 확인하세요.",
  "control.execution.404":
    "제어 서비스에 이 에이전트의 리비전이 없어 보여 줄 실행이 없습니다. 페이지를 새로고침해 다시 확인하세요.",
  "control.noService":
    "등록된 제어 서비스가 없습니다. 오퍼레이터의 페이지에서 등록하세요.",
  "control.noDelegation": "{name}에 위임이 없습니다.",
  "control.missingOperation":
    "{name}의 위임에 “{operation}”이(가) 포함되어 있지 않습니다.",
} as const;
