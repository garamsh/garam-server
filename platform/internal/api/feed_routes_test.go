package api_test

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	garamapi "github.com/garamsh/garam/api"
)

// waitsForDelivery marks an operation whose answer waits for the policy
// service to hold the change (ADR-0165); every other entry says why the
// operation raises no mark.
const waitsForDelivery = "waits"

// relayed says why a relayed policy write raises no mark: the policy
// service stores it in the call that decides it.
const relayed = "relayed to the policy service, which stores it in the call"

// feedClassification is every operation that writes, by operationId:
// the three API specs' POST, PUT, PATCH and DELETE operations and the
// sign-in callback, which creates a user. It is the check that a route
// added later is decided: an operation absent from it fails the test
// below until its author has read what its write raises in the outbox
// (ADR-0165 item 1) and said whether it waits.
var feedClassification = map[string]string{
	"connectEmailDomain":      "writes email_domains, which no trigger watches",
	"removeEmailDomain":       "writes email_domains and email_addresses, which no trigger watches",
	"checkEmailDomain":        "writes email_domains, which no trigger watches",
	"setBotEmail":             "writes the email tables and bot_answerers, which no trigger watches",
	"sendBotEmail":            "writes the email tables, which no trigger watches",
	"answerBotEmailSend":      "writes the email tables, which no trigger watches",
	"removeEmailReturn":       "writes email_returns, which no trigger watches",
	"nameBotEmailResponsible": "writes bot_answerers, which no trigger watches",
	"createBotWait":           "writes bot_waits, which no trigger watches",
	"deleteBotWait":           "writes bot_waits, which no trigger watches",
	"createBotAutomation":     "writes bot_automations, which no trigger watches",
	"updateBotAutomation":     "writes bot_automations and org_changes, which no trigger watches",
	"deleteBotAutomation":     "writes bot_automations and org_changes, which no trigger watches",
	"updateBotWork":           "writes bot_work_settings, which no trigger watches, and policies through the policy service",
	"stopBotRun":              "writes bot_runs and bot_chat_turns, which no trigger watches",
	"restartBotRun":           "writes bot_runs and the rows it handed out, which no trigger watches",
	"updateOrgBotWork":        "writes orgs.bot_work_*, which no trigger watches",
	"takeKeptSecret":          "writes kept_secrets, which no trigger watches (ADR-0473)",
	// The seats (ADR-0393). An application, a request and changed terms
	// raise nothing until a bot is in the seat.
	"beginMyRemoteList":          "writes the remote_* tables, which no trigger watches (ADR-0447)",
	"appendMyRemoteEntry":        "writes the remote_* tables, which no trigger watches (ADR-0447)",
	"claimMyRemoteDevice":        "writes the remote_* tables, which no trigger watches (ADR-0447)",
	"putMyRemoteKeyDocument":     "writes the remote_* tables, which no trigger watches (ADR-0447)",
	"putMyRemoteLeaving":         "writes the remote_* tables, which no trigger watches (ADR-0447)",
	"leaveRemote":                "writes the remote_* tables, which no trigger watches (ADR-0447)",
	"sendMyRemoteEnvelope":       "writes the remote_* tables, which no trigger watches (ADR-0447)",
	"putMyRemotePushToken":       "writes the remote_* tables, which no trigger watches (ADR-0447)",
	"deleteMyRemotePushToken":    "writes the remote_* tables, which no trigger watches (ADR-0447)",
	"openMyRemoteReader":         "writes the remote_* tables, which no trigger watches (ADR-0447)",
	"tookMyRemoteEnvelopes":      "writes the remote_* tables, which no trigger watches (ADR-0447)",
	"beginMyRemoteApproval":      "writes the remote_* tables, which no trigger watches (ADR-0447)",
	"putMyRemoteApprovalPart":    "writes the remote_* tables, which no trigger watches (ADR-0447)",
	"endMyRemoteApproval":        "writes the remote_* tables, which no trigger watches (ADR-0447)",
	"askMyRemotePc":              "writes the remote_* tables, which no trigger watches (ADR-0514)",
	"answerMyRemoteAsk":          "writes the remote_* tables, which no trigger watches (ADR-0514)",
	"createBotSeat":              "writes the seat tables, which no trigger watches (ADR-0393)",
	"changeBotSeat":              "writes the seat tables, which no trigger watches (ADR-0393)",
	"changeBotSeatTerms":         "writes the seat tables, which no trigger watches (ADR-0393)",
	"applyForBotSeat":            "writes the seat tables, which no trigger watches (ADR-0393)",
	"askForBotSeat":              "writes the seat tables, which no trigger watches (ADR-0393)",
	"approveBotSeat":             "writes the seat tables, which no trigger watches (ADR-0393)",
	"acceptBotSeatTerms":         "writes registered_bots.name, which no trigger watches (ADR-0393)",
	"declineBotSeatTerms":        "writes the seat tables, which no trigger watches (ADR-0393)",
	"moveBotSeat":                "writes the seat tables, which no trigger watches (ADR-0393)",
	"addBotSeatRight":            "writes a list that gives nothing (ADR-0393)",
	"removeBotSeatRight":         "writes a list that gives nothing (ADR-0393)",
	"acceptBotSeat":              waitsForDelivery,
	"deleteBotSeat":              waitsForDelivery,
	"removeBotFromSeat":          waitsForDelivery,
	"declineBotSeat":             waitsForDelivery + " when it ends a registration of before the seats",
	"declineBotSeatApplication":  waitsForDelivery + " when it ends a registration of before the seats",
	"withdrawBotSeatApplication": waitsForDelivery + " when it ends a registration of before the seats",
	"takeBackBotSeat":            waitsForDelivery + " when it ends a registration of before the seats",
	"takeBackSeatMail":           "writes bot_seat_mail, which no trigger watches (ADR-0393)",
	"deleteMyBotMemory":          "writes the cowork tables, which no trigger watches (ADR-0295)",
	"forgetMovedMemory":          "writes the cowork tables, which no trigger watches (ADR-0295)",
	"putMyWebhook":               "writes webhooks, which no trigger watches (garam ADR-0428)",
	"deleteMyWebhook":            "writes webhooks, which no trigger watches (garam ADR-0428)",
	"replaceMyWebhookSecret":     "writes webhooks, which no trigger watches (garam ADR-0428)",
	"takeMyWebhookRequest":       "writes webhook_requests, which no trigger watches (garam ADR-0428)",
	"receiveWebhook":             "writes webhook_requests, which no trigger watches (garam ADR-0428)",
	"putContactIntro":            "feeds nothing: an introduction is the platform's own row (ADR-0394)",
	"assignTaskToMyBot":          "feeds nothing: the errands are the platform's own rows (ADR-0395)",
	"releaseTaskFromMyBot":       "feeds nothing: the errands are the platform's own rows (ADR-0395)",
	"restartMyErrand":            "feeds nothing: the errands are the platform's own rows (ADR-0395)",
	"takeMyErrand":               "feeds nothing: the errands are the platform's own rows (ADR-0395)",
	"keepMyErrandRun":            "feeds nothing: the errands are the platform's own rows (ADR-0395)",
	"endMyErrandRun":             "feeds nothing: the errands are the platform's own rows (ADR-0395)",
	"askMyOwner":                 "feeds nothing: the errands are the platform's own rows (ADR-0395)",
	"handBackToMyOwner":          "feeds nothing: the errands are the platform's own rows (ADR-0395)",
	"answerErrandQuestion":       "feeds nothing: the errands are the platform's own rows (ADR-0395)",
	// openapi.yaml, what waits. It and machine.yaml are garam's, read
	// from the github.com/garamsh/garam/api module at the version go.mod
	// pins (ADR-0333).
	"undoOrgChange": waitsForDelivery + " when the operation it makes does",
	"createOrg":     waitsForDelivery, "deleteOrg": waitsForDelivery,
	"createGroup": waitsForDelivery, "deleteGroup": waitsForDelivery,
	"addGroupMember": waitsForDelivery, "removeGroupMember": waitsForDelivery,
	"putGroupGrant": waitsForDelivery, "deleteGroupGrant": waitsForDelivery,
	"updateOrgMember": waitsForDelivery, "removeOrgMember": waitsForDelivery, "suspendOrgMember": waitsForDelivery, "resumeOrgMember": waitsForDelivery, "leaveOrg": waitsForDelivery, "transferOrgOwnership": waitsForDelivery,
	"createProject": waitsForDelivery, "deleteProject": waitsForDelivery,
	"addProjectMember": waitsForDelivery, "removeProjectMember": waitsForDelivery,
	"updateGroup":      waitsForDelivery + " when the body writes roles",
	"updateProject":    waitsForDelivery + " when the body writes roles",
	"registerPassword": waitsForDelivery, "acceptInvitation": waitsForDelivery,
	"oauthCallback":    waitsForDelivery + " when it created the user",
	"createAppSession": waitsForDelivery + " when a provider's ID token created the user",
	"registerOperator": waitsForDelivery, "deleteOperator": waitsForDelivery,
	"writeOperatorDelegation": waitsForDelivery, "endOperatorDelegation": waitsForDelivery,

	// openapi.yaml, what raises no mark.
	"loginWithReturnPath": "stores a login state", "logout": "ends a session",
	"oauthFormCallback": "sets a cookie and redirects to oauthCallback",
	"loginPassword":     "opens a session of a user that exists", "requestDeviceCode": "stores a device grant",
	"requestMyDeletion": waitsForDelivery + ", and answers as stored where the wait ends first", "cancelMyDeletion": waitsForDelivery + ", and answers as stored where the wait ends first",
	"requestEmailCode":         "stores and mails a code",
	"receiveAppleNotification": "deletes sessions, device approvals and held sign-ins, which feed nothing",
	"verifyEmailCode":          "makes a user in no organization, whom no decision reads until they join one, or replaces a password",
	"deviceToken":              "spends a device grant", "decideDeviceCode": "decides a device grant",
	"requestIssuerToken": "spends a code or refresh token, opens a session, mints a token",
	"postUserInfo":       "reads the person a session signs in", "revokeMySession": "ends a session",
	"updateOrg":                        "writes orgs.name, which no trigger watches",
	"setMyPhoto":                       "writes user_photos, which no trigger watches",
	"deleteMyPhoto":                    "writes user_photos, which no trigger watches",
	"updateMe":                         "writes users.nickname, which no trigger watches",
	"declarePersonalBot":               "writes personal_bots, which no trigger watches",
	"deletePersonalBot":                "writes personal_bots, which no trigger watches",
	"switchOffPersonalBot":             "writes personal_bots, which no trigger watches",
	"switchOnPersonalBot":              "writes personal_bots, which no trigger watches",
	"switchOffBot":                     "writes bot_switch_offs, which no trigger watches",
	"switchOnBot":                      "writes bot_switch_offs, which no trigger watches",
	"updateMyPreferences":              "writes users.preferences, which no trigger watches",
	"addMySignIn":                      "writes user_sign_ins, password_credentials, held_sign_ins and audit_account_events, which no trigger watches",
	"removeMySignIn":                   "writes user_sign_ins, password_credentials, sessions, device_authorizations and audit_account_events, which no trigger watches",
	"createAccountOfHeldSignIn":        waitsForDelivery + " when it created the user",
	"changeMyPassword":                 "writes password_credentials, sessions, device_authorizations and audit_account_events, which no trigger watches",
	"requestBotRegistration":           "writes registered_bots, which no trigger watches (ADR-0251)",
	"reviseBotSoul":                    "writes registered_bots, which no trigger watches (ADR-0251)",
	"approveBotRegistration":           "writes registered_bots, which no trigger watches (ADR-0251)",
	"setBotIsolation":                  "writes registered_bots, which no trigger watches (ADR-0251)",
	"setBotAI":                         "writes registered_bots, which no trigger watches (ADR-0251)",
	"setBotLook":                       "writes registered_bots, which no trigger watches (ADR-0251)",
	"setDeclaredBotLook":               "writes bot_looks, which no trigger watches (ADR-0438)",
	"endBotRegistration":               "sets registered_bots.state, which no trigger watches (ADR-0251)",
	"addProductItem":                   "writes the product tables, which no trigger watches (ADR-0266)",
	"addProductProcess":                "writes the product tables, which no trigger watches (ADR-0266)",
	"postChatMessage":                  "writes the chat tables, which no trigger watches (ADR-0274)",
	"askInBotChat":                     "writes the chat and cowork tables, which no trigger watches (ADR-0432)",
	"answerChatCard":                   "writes the chat tables, which no trigger watches (ADR-0432)",
	"sendOrgMail":                      "writes the org mail tables, which no trigger watches (ADR-0282)",
	"addCoworkPageActionItem":          waitsForDelivery + " when it shares the page",
	"changeCoworkMemoryPage":           "writes the cowork tables, which no trigger watches (ADR-0363)",
	"changeCoworkPage":                 "writes the cowork tables, which no trigger watches (ADR-0363)",
	"changeCoworkPageSheet":            "writes the cowork tables, which no trigger watches (ADR-0363)",
	"createCoworkPage":                 waitsForDelivery + " when it shares the page",
	"createOrgSkill":                   "writes the cowork tables, which no trigger watches (ADR-0363)",
	"addPublicSkill":                   "writes the cowork and skills tables, which no trigger watches (ADR-0363, ADR-0429)",
	"applyOrgSkill":                    "writes the skills tables, which no trigger watches (ADR-0429)",
	"changeOrgSkill":                   "writes the skills tables, which no trigger watches (ADR-0429)",
	"deleteOrgSkill":                   "writes the skills tables, which no trigger watches (ADR-0429)",
	"acceptSeatSkills":                 "writes the skills tables, which no trigger watches (ADR-0429)",
	"editCoworkPage":                   "writes the cowork tables, which no trigger watches (ADR-0363)",
	"moveCoworkPage":                   "writes the cowork tables, which no trigger watches (ADR-0363)",
	"nameCoworkPageVersion":            "writes the cowork tables, which no trigger watches (ADR-0363)",
	"pushCoworkPageLive":               "writes the cowork tables, which no trigger watches (ADR-0363)",
	"putCoworkPageFile":                "writes the cowork tables, which no trigger watches (ADR-0363)",
	"queryCoworkView":                  "writes the cowork tables, which no trigger watches (ADR-0363)",
	"previewCoworkPageMove":            "rolls back the transaction it moves the page in (ADR-0429)",
	"recordCoworkPageRun":              "writes the cowork tables, which no trigger watches (ADR-0363)",
	"rememberCoworkPage":               "writes the cowork tables, which no trigger watches (ADR-0363)",
	"restoreCoworkPage":                "writes the cowork tables, which no trigger watches (ADR-0363)",
	"revertCoworkPage":                 "writes the cowork tables, which no trigger watches (ADR-0363)",
	"setCoworkPageProperties":          waitsForDelivery + " when it shares the page",
	"startCoworkPageMeeting":           waitsForDelivery + " when it shares the page",
	"takeBackCoworkPageChanges":        "writes the cowork tables, which no trigger watches (ADR-0363)",
	"trashCoworkPage":                  "writes the cowork tables, which no trigger watches (ADR-0363)",
	"startCoworkUpload":                "writes the cowork tables, which no trigger watches (ADR-0385)",
	"putCoworkUploadPart":              "writes the cowork tables, which no trigger watches (ADR-0385)",
	"finishCoworkUpload":               "writes the cowork tables, which no trigger watches (ADR-0385)",
	"cancelCoworkUpload":               "writes the cowork tables, which no trigger watches (ADR-0385)",
	"viewCoworkFile":                   "refuses, and writes nothing (ADR-0385)",
	"createCoworkNode":                 waitsForDelivery + " when it shares the page",
	"changeCoworkNode":                 waitsForDelivery + " when it shares the page",
	"trashCoworkNode":                  "writes the cowork tables, which no trigger watches (ADR-0287)",
	"moveCoworkNode":                   "writes the cowork tables, which no trigger watches (ADR-0287)",
	"restoreCoworkNode":                "writes the cowork tables, which no trigger watches (ADR-0287)",
	"purgeCoworkNode":                  "writes the cowork tables, which no trigger watches (ADR-0287)",
	"putCoworkFile":                    "writes the cowork tables, which no trigger watches (ADR-0287)",
	"pushCoworkLive":                   "writes the cowork tables, which no trigger watches (ADR-0338)",
	"previewLinks":                     "is a POST that reads: it sends the links in a body and writes nothing",
	"previewMyLinks":                   "is a POST that reads: it sends the links in a body and writes nothing",
	"catchUpCoworkLive":                "is a POST that reads: it sends the state vector in a body and writes nothing (ADR-0338)",
	"makeCoworkDraftKey":               "writes cowork_draft_keys and cowork_space_keys, which no trigger watches",
	"putCoworkCursor":                  "writes nothing: a place is passed to the open streams and kept nowhere (ADR-0428)",
	"pinCoworkNode":                    "writes the cowork tables, which no trigger watches (ADR-0288)",
	"unpinCoworkNode":                  "writes the cowork tables, which no trigger watches (ADR-0288)",
	"rememberCowork":                   "writes the cowork tables, which no trigger watches (ADR-0295)",
	"changeCoworkMemory":               "writes the cowork tables, which no trigger watches (ADR-0295)",
	"forgetCoworkMemory":               "writes the cowork tables, which no trigger watches (ADR-0295)",
	"recordCoworkTodoRun":              "writes the cowork tables, which no trigger watches (ADR-0294)",
	"setCoworkRoomMembers":             "writes the cowork tables, which no trigger watches (ADR-0293)",
	"postCoworkRoomMessage":            "writes the cowork tables, which no trigger watches (ADR-0293)",
	"startCoworkMeeting":               waitsForDelivery + " when it shares the page",
	"endCoworkMeeting":                 "writes the cowork tables, which no trigger watches (ADR-0293)",
	"addCoworkMeetingTodo":             waitsForDelivery + " when it shares the page",
	"postBotCoworkRoomMessage":         "writes the cowork tables, which no trigger watches (ADR-0293)",
	"setCoworkShares":                  "writes the cowork tables, which no trigger watches (ADR-0299)",
	"publishCoworkNode":                "writes the cowork tables, which no trigger watches (ADR-0299)",
	"unpublishCoworkNode":              "writes the cowork tables, which no trigger watches (ADR-0299)",
	"commentCoworkNode":                "writes the cowork tables, which no trigger watches (ADR-0299)",
	"putCoworkCopy":                    "writes the cowork tables, which no trigger watches (ADR-0299)",
	"deleteCoworkCopy":                 "writes the cowork tables, which no trigger watches (ADR-0299)",
	"setCoworkCopyShares":              "writes the cowork tables, which no trigger watches (ADR-0299)",
	"commentCoworkCopy":                "writes the cowork tables, which no trigger watches (ADR-0299)",
	"changeCoworkSharedPage":           "writes the cowork tables, which no trigger watches (ADR-0299)",
	"commentCoworkSharedPage":          "writes the cowork tables, which no trigger watches (ADR-0299)",
	"changeBotCoworkSharedPage":        "writes the cowork tables, which no trigger watches (ADR-0299)",
	"commentBotCoworkSharedPage":       "writes the cowork tables, which no trigger watches (ADR-0299)",
	"readMyCoworkNotices":              "writes the cowork tables, which no trigger watches (ADR-0381)",
	"readBotCoworkNotices":             "writes the cowork tables, which no trigger watches (ADR-0381)",
	"deferCoworkTask":                  "writes the cowork tables, which no trigger watches (ADR-0381)",
	"resumeCoworkTask":                 "writes the cowork tables, which no trigger watches (ADR-0381)",
	"setOrgService":                    "writes org_services, which no trigger watches (ADR-0467)",
	"createTask":                       "writes the task tables, which no trigger watches (ADR-0467)",
	"markMyInbox":                      "writes the Inbox rows, which no trigger watches (ADR-0467)",
	"markBotInbox":                     "writes the Inbox rows, which no trigger watches (ADR-0467)",
	"changeTask":                       "writes the task tables, which no trigger watches (ADR-0467)",
	"deleteTask":                       "writes the task tables, which no trigger watches (ADR-0467)",
	"giveTaskToMyBot":                  "feeds nothing: the errands are the base's own rows (ADR-0492)",
	"takeTaskFromMyBot":                "feeds nothing: the errands are the base's own rows (ADR-0492)",
	"moveTask":                         "writes the task tables, which no trigger watches (ADR-0467)",
	"linkTask":                         "writes the task tables, which no trigger watches (ADR-0467)",
	"unlinkTask":                       "writes the task tables, which no trigger watches (ADR-0467)",
	"answerTaskQuestion":               "writes the task tables, which no trigger watches (ADR-0467)",
	"confirmTask":                      "writes the task tables, which no trigger watches (ADR-0467)",
	"withdrawTaskQuestion":             "writes the task tables, which no trigger watches (ADR-0467)",
	"commentTask":                      "writes the task tables, which no trigger watches (ADR-0467)",
	"changeTaskComment":                "writes the task tables, which no trigger watches (ADR-0467)",
	"deleteTaskComment":                "writes the task tables, which no trigger watches (ADR-0467)",
	"setTaskReaders":                   "writes the task tables, which no trigger watches (ADR-0467)",
	"answerCoworkQuestion":             "writes the cowork tables, which no trigger watches (ADR-0381)",
	"withdrawCoworkQuestion":           "writes the cowork tables, which no trigger watches (ADR-0381)",
	"createCoworkTask":                 waitsForDelivery + " when it shares the page",
	"moveCoworkTask":                   waitsForDelivery + " when it shares the page",
	"changeCoworkComment":              "writes the cowork tables, which no trigger watches (ADR-0383)",
	"deleteCoworkComment":              "writes the cowork tables, which no trigger watches (ADR-0383)",
	"changeCoworkCopyComment":          "writes the cowork tables, which no trigger watches (ADR-0383)",
	"deleteCoworkCopyComment":          "writes the cowork tables, which no trigger watches (ADR-0383)",
	"changeCoworkSharedPageComment":    "writes the cowork tables, which no trigger watches (ADR-0383)",
	"deleteCoworkSharedPageComment":    "writes the cowork tables, which no trigger watches (ADR-0383)",
	"changeBotCoworkSharedPageComment": "writes the cowork tables, which no trigger watches (ADR-0383)",
	"deleteBotCoworkSharedPageComment": "writes the cowork tables, which no trigger watches (ADR-0383)",
	"readChat":                         "writes the chat tables, which no trigger watches (ADR-0274)",
	"stopChatWork":                     "writes the chat turn tables, which no trigger watches (ADR-0418)",
	"setChatSettings":                  "writes the chat tables, which no trigger watches (ADR-0413)",
	"deleteChat":                       "writes the chat tables, which no trigger watches (ADR-0413)",
	"reportPresence":                   "writes the presence table, which no trigger watches (ADR-0278)",
	"reportMyRunner":                   "writes the presence tables, which no trigger watches (ADR-0395)",
	"giveWork":                         "writes the work item table, which no trigger watches (ADR-0278)",
	"changeWorkItem":                   "writes the work item table, which no trigger watches (ADR-0278)",
	"postBotChatMessage":               "writes the chat tables, which no trigger watches (ADR-0276)",
	"readBotChat":                      "writes the chat tables, which no trigger watches (ADR-0276)",
	"changeProduct":                    "writes the product tables, which no trigger watches (ADR-0266)",
	"changeProductItem":                "writes the product tables, which no trigger watches (ADR-0266)",
	"changeProductProcess":             "writes the product tables, which no trigger watches (ADR-0266)",
	"prepareOrgExport":                 "writes org_exports, inbox_rows and org_changes, which feed nothing (ADR-0479)",
	"cancelOrgExport":                  "writes org_exports and org_changes, which feed nothing (ADR-0479)",
	"allowStaffAccess":                 "writes staff_grants, staff_grant_scopes, inbox_rows and org_changes, which feed nothing (ADR-0479)",
	"changeStaffAccess":                "writes staff_grants, staff_grant_scopes, inbox_rows and org_changes, which feed nothing (ADR-0479)",
	"endStaffAccess":                   "writes staff_grants, inbox_rows and org_changes, which feed nothing (ADR-0479)",
	"deleteOrgExport":                  "writes org_exports and org_changes, which feed nothing (ADR-0479)",
	"createProduct":                    "writes the product tables, which no trigger watches (ADR-0266)",
	"finishProductItem":                "writes the product tables, which no trigger watches (ADR-0266)",
	"handOnProductItem":                "writes the product tables, which no trigger watches (ADR-0266)",
	"uploadOrderFile":                  "writes the order file table, which no trigger watches (ADR-0275)",
	"addOrderResult":                   "writes the order file table, which no trigger watches (ADR-0275)",
	"removeOrderResult":                "writes the order file table, which no trigger watches (ADR-0275)",
	"placeOrder":                       "writes the order tables, which no trigger watches (ADR-0267)",
	"setProductLimits":                 "writes two columns of the organization row that the policy does not read (ADR-0284)",
	"withdrawOrder":                    "writes the order tables, which no trigger watches (ADR-0267)",
	"askOrderChanges":                  "writes the order tables, which no trigger watches (ADR-0267)",
	"sayToMaker":                       "writes the order tables, which no trigger watches (ADR-0267)",
	"sayToOrderer":                     "writes the order tables, which no trigger watches (ADR-0267)",
	"promoteProduct":                   "writes the product tables, which no trigger watches (ADR-0266)",
	"publishProduct":                   "writes the product tables, which no trigger watches (ADR-0266)",
	"removeProduct":                    "writes the product tables, which no trigger watches (ADR-0266)",
	"removeProductProcess":             "writes the product tables, which no trigger watches (ADR-0266)",
	"sendDirectMessage":                "writes direct_messages, which no trigger watches (garam ADR-0498)",
	"sendSeatMail":                     "writes registered_bot_mail, which no trigger watches (ADR-0251)",
	"sendTeamMail":                     "writes team_mail, which no trigger watches (ADR-0394)",
	"takeTeamMail":                     "writes team_mail, which no trigger watches (ADR-0394)",
	"replyTeamMail":                    "writes team_mail, which no trigger watches (ADR-0394)",
	"sendRegisteredBotMail":            "writes registered_bot_mail, which no trigger watches (ADR-0251)",
	"takeRegisteredBotMail":            "writes registered_bot_mail, which no trigger watches (ADR-0255)",
	"replyRegisteredBotMail":           "writes registered_bot_mail, which no trigger watches (ADR-0255)",
	"issueRegisteredBotCredential":     "writes registered_bot_credentials, which no trigger watches (ADR-0255)",
	"beginBotRun":                      "writes bot_runs, which no trigger watches (ADR-0475)",
	"renewBotRun":                      "writes bot_runs, which no trigger watches (ADR-0475)",
	"endBotRun":                        "writes bot_runs, which no trigger watches (ADR-0475)",
	"forgetInstanceBotRuns":            "deletes from bot_run_places, which no trigger watches (ADR-0475)",
	"forgetRegisteredBotRuns":          "deletes from bot_run_places, which no trigger watches (ADR-0475)",
	"reportRegisteredBotPresence":      "writes presence_states, which no trigger watches (ADR-0279)",
	"recordRegisteredBotAccess":        "writes registered_bot_access_traces, which no trigger watches (ADR-0255)",
	"checkPermissions":                 "reads", "checkBotPermissions": "reads", "checkCoworkBotRead": "reads", "renameBot": "writes bots.name, which no trigger watches",
	"setBotContact":    "writes bots.contact_public, which no trigger watches",
	"updateOperator":   "writes the name and description, which no trigger watches",
	"issueOperatorKey": "writes operator_keys", "revokeOperatorKey": "writes operator_keys",
	"setOperatorManager":           "writes operators.manager, which no trigger watches",
	"setOperatorControlEndpoint":   "writes operators.control_endpoint, which no trigger watches",
	"clearOperatorControlEndpoint": "writes operators.control_endpoint, which no trigger watches",
	"mintOperationAuthority":       "mints a token",
	// Iam::Installation and Iam::Instance are fed (ADR-0192), so their
	// creation and deletion wait; their other writes are rows no trigger
	// watches.
	"createInstallation": waitsForDelivery, "deleteInstallation": waitsForDelivery,
	"createInstance": waitsForDelivery, "deleteInstance": waitsForDelivery,
	"updateInstance":                    "writes the name, description and kind, which no trigger watches",
	"reissueInstanceRegistrationToken":  "writes instance_registration_tokens",
	"revokeInstanceKey":                 "writes instance_keys",
	"createInstanceDeclaration":         "writes bot_declarations, which no trigger watches",
	"putInstanceDeclaration":            "writes bot_declarations, which no trigger watches",
	"deleteInstanceDeclaration":         "writes bot_declarations, which no trigger watches",
	"startBotWorkspace":                 "writes bot_declarations, which no trigger watches",
	"stopBotWorkspace":                  "writes bot_declarations, which no trigger watches",
	"restartBotWorkspaces":              "writes bot_declarations, which no trigger watches",
	"putBotPlugins":                     "writes bot_declarations, which no trigger watches",
	"openBotWorkspacePort":              "sends a call on the live channel and writes nothing",
	"closeBotWorkspacePort":             "sends a call on the live channel and writes nothing",
	"openBotWorkspacePortPreview":       "writes preview_sessions, which feeds nothing",
	"putPluginReferences":               "writes plugin_references, which feeds nothing",
	"putPluginRegistryCredential":       "writes plugin_registry_credentials, which feeds nothing",
	"deletePluginRegistryCredential":    "writes plugin_registry_credentials, which feeds nothing",
	"startConnection":                   "writes connection_flows, which feeds nothing",
	"startSlackLink":                    "writes slack_link_tries, which feeds nothing",
	"endSlackLink":                      "writes slack_people and org_changes, which feed nothing",
	"giveBotSlackChannel":               "writes slack_channel_bots, slack_channels and org_changes, which feed nothing",
	"takeBotSlackChannel":               "writes slack_channel_bots, slack_channels and org_changes, which feed nothing",
	"setSlackChannelUnnamed":            "writes slack_channels and org_changes, which feed nothing",
	"deleteConnection":                  "writes connections and audit_connection_events, which feed nothing",
	"putConnectionAllowList":            "writes connection_allowed_bots and audit_connection_events, which feed nothing",
	"setBotConnection":                  "writes connection_bots, which feeds nothing",
	"removeBotConnection":               "writes connection_bots, which feeds nothing",
	"setBotAnswerer":                    "writes bot_answerers, which feeds nothing",
	"answerConnectionCall":              "writes connection_calls, which feeds nothing",
	"callBotConnectionTool":             "writes connection_calls, which feeds nothing",
	"issueRegisteredBotConnectionToken": "writes audit_connection_tokens and, renewing, connections and audit_connection_events, which feed nothing",
	"putTrustPolicy":                    "writes org_trust_policies, which feeds nothing",
	"deleteTrustPolicy":                 "writes org_trust_policies, which feeds nothing",
	"createInvitation":                  "writes invitations", "revokeInvitation": "writes invitations",
	// The relayed writes (ADR-0169): the service stores in the call.
	"createIamPolicy": relayed, "createIamPolicyVersion": relayed,
	"activateIamPolicy": relayed, "rollbackIamPolicy": relayed,
	"deleteIamPolicy":           relayed,
	"renameIamPolicy":           relayed,
	"deactivateIamPolicy":       relayed,
	"testPermissions":           "the service stores no policy, and what it records of a question feeds nothing",
	"checkIamPolicy":            "the service stores nothing",
	"tryIamPolicy":              "the service stores no policy, and a trial's record feeds nothing",
	"acceptInstallationActions": relayed, "updateApp": relayed,
	"createApp": "writes apps, which feeds nothing", "deleteApp": waitsForDelivery,
	"addAppKey": "writes app_keys", "deleteAppKey": "writes app_keys",
	"grantInstallationBotHosting": relayed, "withdrawInstallationBotHosting": relayed,
	// machine.yaml, what waits.
	"createManagedBot": waitsForDelivery, "admitBotEnrollment": waitsForDelivery + " when it admits a new bot",
	// machine.yaml, what raises no mark.
	"exchangeClientAssertion": "mints a token",
	"introspectIssuedToken":   "reads", "mintBotAccessToken": "mints a token",
	"reportProvisioningState": "writes bots.provisioning_state, which no trigger watches",
	"reportRuntimeState":      "writes bots.runtime_state, which no trigger watches",
	"reportBotPresence":       "writes presence_states, which no trigger watches (ADR-0280)",
	"postMessage":             "writes messages", "postOutboxMessage": "writes messages",
	"claimMessage": "writes messages", "renewClaim": "writes messages", "forwardTurnEvent": "forwards",
	"completeClaim": "writes messages", "introspectOperationAuthority": "reads",
	"pollBotMailbox":       "writes messages and dpop_jtis, which no trigger watches",
	"ackBotMailbox":        "writes messages and dpop_jtis, which no trigger watches",
	"pollBotChat":          "writes bot_chat_turns and dpop_jtis, which no trigger watches",
	"beginBotChatTurn":     "writes bot_chat_turns and dpop_jtis, which no trigger watches",
	"replyBotChat":         "writes org_messages, bot_chat_turns and dpop_jtis, which no trigger watches",
	"ackBotChatForget":     "writes bot_chat_forgets and dpop_jtis, which no trigger watches",
	"reportBotChatWork":    "writes the chat work tables and dpop_jtis, which no trigger watches",
	"introspectController": "reads", "activateBot": "writes bot_executions",
	"deactivateBot": "writes bot_executions", "introspectBotExecution": "reads",
	"recoverBotCredential": "writes bot_executions", "prepareBotEnrollment": "stores an approval",
	// bot/api/cluster-connection/v1alpha1/openapi.yaml, read from garam's
	// bot/api module at the version go.mod pins (ADR-0196), what raises
	// no mark.
	"register":             "writes instance_keys, instance_registration_tokens and instance_workload_identities",
	"rotateKey":            "writes instance_keys",
	"setWorkloadIdentity":  "writes instance_workload_identities and instance_jtis, which feed nothing",
	"report":               "answers unimplemented until #2050 decides what it writes",
	"issueConnectionToken": "writes audit_connection_tokens and, renewing, connections and audit_connection_events, which feed nothing",
}

// TestFeedClassification_NamesEveryOperationThatWrites holds that the
// table above and the specs agree: a written operation the table does
// not name is a route nobody has decided, and an entry naming no
// operation is a decision about a route that is gone. An operation the
// generated server leaves out has no route, and is decided by the change
// that builds it.
func TestFeedClassification_NamesEveryOperationThatWrites(t *testing.T) {
	written := map[string]string{}
	clusterConnection, err := os.ReadFile(filepath.Join(pinnedModuleDir(t, "github.com/garamsh/garam/bot/api"),
		"cluster-connection", "v1alpha1", "openapi.yaml"))
	require.NoError(t, err)
	for _, raw := range [][]byte{garamapi.OpenAPI, garamapi.Machine, clusterConnection} {
		var doc struct {
			Paths map[string]map[string]struct {
				OperationID string `yaml:"operationId"`
			} `yaml:"paths"`
		}
		require.NoError(t, yaml.Unmarshal(raw, &doc))
		for path, methods := range doc.Paths {
			for method, op := range methods {
				switch strings.ToUpper(method) {
				case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
					written[op.OperationID] = method + " " + path
				case http.MethodGet:
					if op.OperationID == "oauthCallback" {
						written[op.OperationID] = method + " " + path
					}
				}
			}
		}
	}
	for _, id := range unbuiltOperations(t) {
		delete(written, id)
	}
	var undecided, gone []string
	for id, route := range written {
		if _, ok := feedClassification[id]; !ok {
			undecided = append(undecided, id+" ("+route+")")
		}
	}
	for id := range feedClassification {
		if _, ok := written[id]; !ok {
			gone = append(gone, id)
		}
	}
	sort.Strings(undecided)
	sort.Strings(gone)
	assert.Empty(t, undecided, "decide whether each waits for the policy service (ADR-0165)")
	assert.Empty(t, gone, "these name no written operation")
}

// unbuiltOperations are the operations of openapi.yaml and
// machine.yaml the generated servers leave out (api/oapi-codegen.yaml,
// api/machine-codegen.yaml).
func unbuiltOperations(t *testing.T) []string {
	t.Helper()
	var unbuilt []string
	for _, name := range []string{"oapi-codegen.yaml", "machine-codegen.yaml"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "api", name))
		require.NoError(t, err)
		var config struct {
			Output struct {
				Exclude []string `yaml:"exclude-operation-ids"`
			} `yaml:"output-options"`
		}
		require.NoError(t, yaml.Unmarshal(raw, &config))
		unbuilt = append(unbuilt, config.Output.Exclude...)
	}
	return unbuilt
}

// pinnedModuleDir answers the folder of the module this module's go.mod
// pins at path, in the module cache, where the specifications garam
// owns are read from.
func pinnedModuleDir(t *testing.T, path string) string {
	t.Helper()
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", path).Output()
	require.NoError(t, err, "go list -m %s", path)
	dir := strings.TrimSpace(string(out))
	require.NotEmpty(t, dir, "go list -m %s named no folder: the module is not downloaded", path)
	return dir
}
