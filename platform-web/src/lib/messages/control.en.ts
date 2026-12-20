// What a person reads when a hosted operator's control service refuses a
// call or cannot be reached, in English. Merged into `en` in en.ts.
export const controlEn = {
  "control.unavailable":
    "The control service is unavailable, so its controls are disabled. Groups, members and agents are unaffected.",
  "control.refused":
    "The control service refused this request. Try again; if it keeps refusing, ask an administrator to check the operator on its page.",
  "control.unanswered":
    "{name}'s control service did not answer, so what it reports of the operators it serves was not checked.",
  "control.unreadable":
    "The control service answered outside the agreed contract.",
  "control.kind.invalid_api_key_ref":
    "An API key reference is written as secret-name/key: the Secret that holds the key, a slash, and the key in it. Correct the reference and try again.",
  "control.kind.embedding_required":
    "This model needs an embeddings endpoint. Give the embedding's base URL and model name, then try again.",
  "control.kind.embedding_immutable":
    "An agent's embeddings endpoint can't be changed or removed once it is set. Keep the base URL and model name it has.",
  "control.status.400":
    "The control service couldn't read the request the console sent. Reload the page and try again.",
  "control.status.401":
    "The control service didn't accept garam's authority for this request. Try again in a moment.",
  "control.status.403":
    "The control service refused this for you: garam no longer authorizes it, or the operator's delegation no longer covers it. Reload the page to see what you can do now.",
  "control.status.404":
    "The control service holds nothing here for this organization. Reload the page to see what it holds now.",
  "control.status.409":
    "The control service already holds a different request like this one. Reload the page and try again.",
  "control.create.embedding_required":
    "This template version names a model without an embeddings endpoint, so no agent can start from it. Publish a version that names one, then create the agent from that version.",
  "control.create.invalid_api_key_ref":
    "This template version's API key reference isn't written as secret-name/key, so no agent can start from it. Publish a version with a corrected reference, then create the agent from that version.",
  "control.create.403":
    "garam refused to create an agent on that controller for you. Choose another controller, or ask an admin of the organization to check the operator's delegation.",
  "control.create.404":
    "That template version or its profile is no longer published. Reload the page and choose from what is.",
  "control.create.409":
    "The control service holds an agent or request that conflicts with this one. Reload the page; an agent that was created is listed there.",
  "control.publish.400":
    "The control service couldn't read this version. Check every field, then publish again.",
  "control.publish.404":
    "That profile version isn't published. Check the profile's name and version against the published profiles.",
  "control.publish.409":
    "This conflicts with a publication the control service already recorded. Publish again.",
  "control.templateRead.404":
    "That template version isn't published here any more. Reload the page to see what is.",
  "control.execution.404":
    "The control service holds no revision for this agent, so it has no execution to show. Reload the page to check again.",
  "control.noService":
    "No control service is registered. Register one on an operator's page.",
  "control.noDelegation": "{name} holds no delegation.",
  "control.missingOperation":
    "{name}'s delegation does not include “{operation}”.",
} as const;
