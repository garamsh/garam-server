/** The orgs feature's Server Actions: what a client module may call. */
import { ordering } from "./api/cowork-order";
import * as taskReads from "./api/cowork-tasks-reads";
import * as coworkWrites from "./api/cowork-writes";
import * as seatWrites from "./api/seat-port";
import * as ruleWrites from "./api/permission-port";
import * as libraryWrites from "./api/skill-library";
import * as skillWrites from "./api/skill-port";
import * as teamWrites from "./api/team-port";

export {
  acceptInvitation,
  type AcceptInvitationState,
} from "./api/accept-invitation";
export {
  createInstance,
  type CreateInstanceState,
} from "./api/create-instance";
export type { InstanceConnection } from "./api/apps";
export {
  deleteInstance,
  type DeleteInstanceState,
} from "./api/delete-instance";
export { installApp, type InstallAppState } from "./api/install-app";
export {
  cancelOrgExport,
  deleteOrgExport,
  prepareOrgExport,
  type DeleteOrgExportState,
  type OrgExportWrite,
} from "./api/org-export-writes";
export {
  putBotPlugins,
  readPluginVersions,
  restartBotWorkspaces,
  type BotPluginsWriteResult,
  type PluginVersionsResult,
  type RestartResult,
} from "./api/bot-plugin-writes";
export { runBots, type RunBotsState } from "./api/bot-run-writes";
export {
  closeBotWorkspacePort,
  openBotWorkspacePort,
  openBotWorkspacePortPreview,
  type BotWorkspacePort,
  type BotWorkspacePortPreviewResult,
  type BotWorkspacePortWriteResult,
  type BotWorkspacePortsResult,
  type PortRefusal,
} from "./api/bot-workspace-ports";
export {
  deletePersonalBot,
  type DeletePersonalBotState,
} from "./api/delete-personal-bot";
export {
  suspendOrgMember,
  type SuspendOrgMemberState,
} from "./api/suspend-org-member";
export { declareBot, type DeclareBotState } from "./api/declare-bot";
export { giveBotParts, type BotParts } from "./api/give-bot-parts";
export { editBot, type EditBotState } from "./api/edit-bot";
export { removeBotTool, type RemoveBotToolState } from "./api/remove-bot-tool";
export {
  removeBotConnection,
  setBotAnswerer,
  setBotConnection,
  type BotConnectorState,
} from "./api/bot-connection-writes";
export { setBotLook, type SetBotLookState } from "./api/declared-bot-look";
export {
  deleteConnection,
  putConnectionAllowList,
  beginConnection,
  startConnection,
  type BeginConnectionState,
  type ConnectionWriteState,
  type StartConnectionState,
} from "./api/connection-writes";
export {
  startSlackLink,
  type StartSlackLinkState,
} from "./api/slack-link-writes";
export {
  grantInstallationBotHosting,
  withdrawInstallationBotHosting,
  type InstallationBotHostingState,
} from "./api/installation-bot-hosting";
export {
  reissueInstanceToken,
  type ReissueInstanceTokenState,
} from "./api/reissue-instance-token";
export {
  revokeInstanceKey,
  type RevokeInstanceKeyState,
} from "./api/revoke-instance-key";
export { uninstallApp, type UninstallAppState } from "./api/uninstall-app";
export {
  addGroupMember,
  type AddGroupMemberState,
} from "./api/add-group-member";
export {
  addMembersToTeam,
  type AddMembersToTeamState,
} from "./api/add-members-to-team";
export {
  addProjectMember,
  type AddProjectMemberState,
} from "./api/add-project-member";
export {
  saveControlEndpoint,
  type ControlEndpointState,
} from "./api/save-control-endpoint";
export {
  createInvitation,
  type CreateInvitationState,
} from "./api/create-invitation";
export {
  leaveFromProfile,
  leaveOrg,
  type LeaveOrgState,
} from "./api/leave-org";
export {
  removeOrgMember,
  type RemoveOrgMemberState,
} from "./api/remove-org-member";
export {
  transferOrgOwnership,
  type TransferOrgOwnershipState,
} from "./api/transfer-org-ownership";
export {
  updateOrgMember,
  type UpdateOrgMemberState,
} from "./api/update-org-member";
export { createOrg, type CreateOrgState } from "./api/create-org";
export { createProject, type CreateProjectState } from "./api/create-project";
export { deleteOrg, type DeleteOrgState } from "./api/delete-org";
export { grantDelegation, type DelegationState } from "./api/grant-delegation";
export { withdrawDelegation } from "./api/withdraw-delegation";
export {
  deleteOperator,
  type DeleteOperatorState,
} from "./api/delete-operator";
export { checkPolicy } from "./api/check-policy";
export { testPermissions } from "./api/test-permissions";
export { deleteProject, type DeleteProjectState } from "./api/delete-project";
export {
  issueOperatorKey,
  type IssueOperatorKeyState,
} from "./api/issue-operator-key";
export { mintOperationAuthority } from "./api/mint-operation-authority";
export {
  registerOperator,
  type RegisterOperatorState,
} from "./api/register-operator";
export {
  deleteGroupGrant,
  putGroupGrant,
  type GroupGrantState,
} from "./api/group-grants";
export {
  removeGroupMember,
  type RemoveGroupMemberState,
} from "./api/remove-group-member";
export {
  removeProjectMember,
  type RemoveProjectMemberState,
} from "./api/remove-project-member";
export { renameAgent, type RenameAgentState } from "./api/rename-agent";
export {
  revokeInvitation,
  type RevokeInvitationState,
} from "./api/revoke-invitation";
export {
  revokeOperatorKey,
  type RevokeOperatorKeyState,
} from "./api/revoke-operator-key";
export {
  searchOrgObjects,
  type FoundKind,
  type FoundObject,
  type ObjectSearch,
} from "./api/search-org-objects";
export {
  updateOperator,
  type UpdateOperatorState,
} from "./api/update-operator";
export { updateProject, type UpdateProjectState } from "./api/update-project";
export {
  setOrgBotReach,
  setOrgErrands,
  updateOrg,
  type SetBotReachState,
  type SetErrandsState,
  type UpdateOrgState,
} from "./api/update-org";
export {
  approveBotRegistration,
  endBotRegistration,
  type RegistrationState,
} from "./api/registration-writes";
export {
  deleteChat,
  markChatRead,
  postChatMessage,
  setChatSettings,
  type ChatPostState,
} from "./api/chat-writes";
export { sendOrgMail, type OrgMailState } from "./api/org-mail-writes";
export {
  changeWorkItem,
  giveWork,
  reportPresence,
} from "./api/presence-writes";
export { changeMenu, readMenu } from "./api/cowork-pages";
// A read asked for after one of these is sent after it.
export const { changeCoworkBody, purgeCoworkNode, restoreCoworkNode } =
  ordering(coworkWrites);
export { changeSharedPage } from "./api/cowork-sharing-writes";
export {
  addProductItem,
  addProductProcess,
  createProduct,
  moveProductItem,
  promoteProduct,
  publishProduct,
  removeOrderResult,
  sayToOrderer,
  setProductLimits,
} from "./api/product-writes";
export {
  askChanges,
  placeOrder,
  sayInOrder,
  withdrawOrder,
} from "./api/store-writes";
// The shared Cowork screens' port is a client module over the page
// actions, so it is reached from here as they are (ADR-0370).
export { answerChatCard, type CardPressed } from "./api/chat-card-writes";
export {
  answered,
  createTaskPort,
  TASK_CHANGED,
  TaskError,
  telling,
} from "./api/cowork-tasks";
export {
  commentsServedOn,
  listMyDoneTasks,
  listMyNotices,
  listMyChatCards,
  listMyTasks,
  readSharedPage,
  mayKeepSeats,
  readSeatLetters,
  readSeatApplications,
  readOlderApplication,
  readSeatMembers,
  readSeatRights,
  readSeats,
  readSeatTeams,
  readSeatTerms,
  offersNewFolder,
  listBotWorkspacePorts,
  listFilePages,
  listMyCoworkAgenda,
  newestMessage,
  readAbouts,
  readTeamsScreen,
  readNotifications,
  readRule,
  readRuleHistory,
  readRuleNames,
  readRules,
  readSkill,
  readSkillMembers,
  readSkills,
  readSkillTeams,
  readSkillVersion,
  readSkillLibrary,
  readLibraryOrgs,
  readBotSkills,
  readSkillText,
} from "./api/cowork-reads";
export { type Newest } from "./api/newest-message";
export {
  tasksServed,
  type NoticeList,
  type TaskList,
} from "./api/cowork-tasks-reads";
export { deferTask, resumeTask } from "./api/cowork-tasks-writes";
export { taskModel, type WireTask } from "./api/cowork-task-model";
export {
  dropDraft,
  forgetKept,
  keepCard,
  keepDraft,
  readCards,
  readDrafts,
} from "./api/task-storage";
export { getPage as readCoworkPage } from "./api/cowork-reads";
export {
  createCoworkPort,
  CoworkError,
  type WebCoworkPort,
} from "./api/cowork-port";
export { createFilePort } from "./api/cowork-files";
export { commentMethods } from "./api/cowork-comments";
export { dropUnsent, holdsUnsent, replyStore } from "./api/cowork-unsent";
export {
  createDraftStore,
  dropDrafts,
  sweepDrafts,
  watchAccount,
} from "./api/cowork-drafts";
export { inTime } from "./api/cowork-wait";
export { readSharedLines } from "./api/cowork-shared-model";
export {
  isBuiltin,
  readProps,
  readTree,
  UNTOUCHED_VIEW,
  withBuiltins,
  type Builtin,
  type WirePage,
  type WireSheet,
} from "./api/cowork-model";
export { type Answer, type ScreenBot } from "./api/team-port";
export {
  type SeatApplicationLetter,
  type SeatAnswer,
  type SeatLetter,
} from "./api/seat-port";
export { type SkillAnswer } from "./api/skill-port";

// The seats' and the teams' writes, and the mark of notices: each holds
// back the reads asked for after it, which are GETs.
export const { markNoticesRead } = ordering(taskReads);
export const { changeTeam, endTeam, joinTeam, leaveTeam, mailTeam, makeTeam } =
  ordering(teamWrites);
export const {
  approveSeatApplication,
  askForSeatBot,
  changeSeatTerms,
  endSeat,
  mailSeatBot,
  makeSeat,
  declineSeat,
  declineSeatTerms,
  refuseSeatApplication,
  removeSeatBot,
  showSeatInstructions,
  takeBackSeatRequest,
  withdrawSeatApplication,
  applyForSeat,
  setSeatTeams,
} = ordering(seatWrites);
export const { applySkill, changeSkill, createSkill, removeSkill } =
  ordering(skillWrites);
export const { addPublicSkill, writeSkill } = ordering(libraryWrites);
export const {
  activateRule,
  createRule,
  makeRuleVersionCurrent,
  removeRule,
  renameRule,
  saveRuleVersion,
  stopRule,
} = ordering(ruleWrites);
export { type PermissionAnswer } from "./api/permission-port";
