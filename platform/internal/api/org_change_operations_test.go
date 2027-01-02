package api_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/garamsh/garam-server/platform/internal/api"
	garamapi "github.com/garamsh/garam/api"
)

// unrecordedOperations is each write under an organization that is no row
// of org_changes, and why.
var unrecordedOperations = map[string]string{
	"undoOrgChange":                     "writes nothing of its own: what it makes is recorded",
	"checkEmailDomain":                  "looks at the DNS and sets nothing of the organization",
	"takeKeptSecret":                    "takes once what an operation made, and the making is recorded",
	"createIamPolicy":                   "a rule's write, which the policy service records",
	"renameIamPolicy":                   "a rule's write, which the policy service records",
	"deleteIamPolicy":                   "a rule's write, which the policy service records",
	"createIamPolicyVersion":            "a rule's write, which the policy service records",
	"activateIamPolicy":                 "a rule's write, which the policy service records",
	"deactivateIamPolicy":               "a rule's write, which the policy service records",
	"rollbackIamPolicy":                 "a rule's write, which the policy service records",
	"checkPermissions":                  "asks a question and changes nothing of the organization",
	"checkIamPolicy":                    "asks a question and changes nothing of the organization",
	"tryIamPolicy":                      "asks a question and changes nothing of the organization",
	"testPermissions":                   "asks a question and changes nothing of the organization",
	"checkBotPermissions":               "asks a question and changes nothing of the organization",
	"checkCoworkBotRead":                "asks a question and changes nothing of the organization",
	"previewLinks":                      "asks a question and changes nothing of the organization",
	"queryCoworkView":                   "asks a question and changes nothing of the organization",
	"previewCoworkPageMove":             "asks a question and changes nothing of the organization",
	"catchUpCoworkLive":                 "asks a question and changes nothing of the organization",
	"viewCoworkFile":                    "asks a question and changes nothing of the organization",
	"deleteOrg":                         "the log goes with the organization",
	"createBotWait":                     "a bot's own, of a conversation it is in",
	"deleteBotWait":                     "a bot's own, of a conversation it is in",
	"createBotAutomation":               "a person's own with a bot, as a chat is",
	"sendTeamMail":                      "what a bot or a person says or takes, not the organization's setting",
	"takeTeamMail":                      "what a bot or a person says or takes, not the organization's setting",
	"replyTeamMail":                     "what a bot or a person says or takes, not the organization's setting",
	"takeBackSeatMail":                  "what a bot or a person says or takes, not the organization's setting",
	"sendDirectMessage":                 "what a bot or a person says or takes, not the organization's setting",
	"sendSeatMail":                      "what a bot or a person says or takes, not the organization's setting",
	"sendRegisteredBotMail":             "what a bot or a person says or takes, not the organization's setting",
	"takeRegisteredBotMail":             "what a bot or a person says or takes, not the organization's setting",
	"replyRegisteredBotMail":            "what a bot or a person says or takes, not the organization's setting",
	"postBotChatMessage":                "what a bot or a person says or takes, not the organization's setting",
	"readBotChat":                       "what a bot or a person says or takes, not the organization's setting",
	"deleteChat":                        "what a bot or a person says or takes, not the organization's setting",
	"setChatSettings":                   "what a bot or a person says or takes, not the organization's setting",
	"postChatMessage":                   "what a bot or a person says or takes, not the organization's setting",
	"readChat":                          "what a bot or a person says or takes, not the organization's setting",
	"stopChatWork":                      "what a bot or a person says or takes, not the organization's setting",
	"askInBotChat":                      "what a bot or a person says or takes, not the organization's setting",
	"answerChatCard":                    "what a bot or a person says or takes, not the organization's setting",
	"answerConnectionCall":              "a bot's call, which audit_connection_calls keeps",
	"callBotConnectionTool":             "a bot's call, which audit_connection_calls keeps",
	"readBotCoworkNotices":              "what a bot or a person says or takes, not the organization's setting",
	"reportRegisteredBotPresence":       "reports of where a bot or a person is",
	"recordRegisteredBotAccess":         "reports of where a bot or a person is",
	"reportPresence":                    "reports of where a bot or a person is",
	"issueRegisteredBotCredential":      "issues a credential, which the credential events record",
	"issueRegisteredBotConnectionToken": "issues a credential, which the credential events record",
	"mintOperationAuthority":            "issues a credential, which the credential events record",
	"openBotWorkspacePort":              "opens a way into a running workspace and changes nothing",
	"closeBotWorkspacePort":             "opens a way into a running workspace and changes nothing",
	"openBotWorkspacePortPreview":       "opens a way into a running workspace and changes nothing",
	"startSlackLink":                    "the link is recorded when it is made",
	"startConnection":                   "the connection is recorded when it is made",
	"forgetMovedMemory":                 "the organization's pages and tasks, which keep their own history",
	"createCoworkNode":                  "the organization's pages and tasks, which keep their own history",
	"changeCoworkNode":                  "the organization's pages and tasks, which keep their own history",
	"trashCoworkNode":                   "the organization's pages and tasks, which keep their own history",
	"pushCoworkLive":                    "the organization's pages and tasks, which keep their own history",
	"putCoworkCursor":                   "the organization's pages and tasks, which keep their own history",
	"moveCoworkNode":                    "the organization's pages and tasks, which keep their own history",
	"restoreCoworkNode":                 "the organization's pages and tasks, which keep their own history",
	"purgeCoworkNode":                   "the organization's pages and tasks, which keep their own history",
	"putCoworkFile":                     "the organization's pages and tasks, which keep their own history",
	"rememberCowork":                    "the organization's pages and tasks, which keep their own history",
	"changeCoworkMemory":                "the organization's pages and tasks, which keep their own history",
	"forgetCoworkMemory":                "the organization's pages and tasks, which keep their own history",
	"pinCoworkNode":                     "the organization's pages and tasks, which keep their own history",
	"unpinCoworkNode":                   "the organization's pages and tasks, which keep their own history",
	"setCoworkRoomMembers":              "the organization's pages and tasks, which keep their own history",
	"postCoworkRoomMessage":             "the organization's pages and tasks, which keep their own history",
	"startCoworkMeeting":                "the organization's pages and tasks, which keep their own history",
	"endCoworkMeeting":                  "the organization's pages and tasks, which keep their own history",
	"addCoworkMeetingTodo":              "the organization's pages and tasks, which keep their own history",
	"postBotCoworkRoomMessage":          "the organization's pages and tasks, which keep their own history",
	"recordCoworkTodoRun":               "the organization's pages and tasks, which keep their own history",
	"setCoworkShares":                   "the organization's pages and tasks, which keep their own history",
	"publishCoworkNode":                 "the organization's pages and tasks, which keep their own history",
	"unpublishCoworkNode":               "the organization's pages and tasks, which keep their own history",
	"commentCoworkNode":                 "the organization's pages and tasks, which keep their own history",
	"changeCoworkComment":               "the organization's pages and tasks, which keep their own history",
	"deleteCoworkComment":               "the organization's pages and tasks, which keep their own history",
	"startCoworkUpload":                 "the organization's pages and tasks, which keep their own history",
	"cancelCoworkUpload":                "the organization's pages and tasks, which keep their own history",
	"putCoworkUploadPart":               "the organization's pages and tasks, which keep their own history",
	"finishCoworkUpload":                "the organization's pages and tasks, which keep their own history",
	"makeCoworkDraftKey":                "the organization's pages and tasks, which keep their own history",
	"createCoworkPage":                  "the organization's pages and tasks, which keep their own history",
	"changeCoworkPage":                  "the organization's pages and tasks, which keep their own history",
	"trashCoworkPage":                   "the organization's pages and tasks, which keep their own history",
	"restoreCoworkPage":                 "the organization's pages and tasks, which keep their own history",
	"moveCoworkPage":                    "the organization's pages and tasks, which keep their own history",
	"setCoworkPageProperties":           "the organization's pages and tasks, which keep their own history",
	"changeCoworkPageSheet":             "the organization's pages and tasks, which keep their own history",
	"editCoworkPage":                    "the organization's pages and tasks, which keep their own history",
	"revertCoworkPage":                  "the organization's pages and tasks, which keep their own history",
	"takeBackCoworkPageChanges":         "the organization's pages and tasks, which keep their own history",
	"nameCoworkPageVersion":             "the organization's pages and tasks, which keep their own history",
	"pushCoworkPageLive":                "the organization's pages and tasks, which keep their own history",
	"putCoworkPageFile":                 "the organization's pages and tasks, which keep their own history",
	"startCoworkPageMeeting":            "the organization's pages and tasks, which keep their own history",
	"addCoworkPageActionItem":           "the organization's pages and tasks, which keep their own history",
	"createCoworkTask":                  "the organization's pages and tasks, which keep their own history",
	"assignTaskToMyBot":                 "the organization's pages and tasks, which keep their own history",
	"releaseTaskFromMyBot":              "the organization's pages and tasks, which keep their own history",
	"answerCoworkQuestion":              "the organization's pages and tasks, which keep their own history",
	"withdrawCoworkQuestion":            "the organization's pages and tasks, which keep their own history",
	"moveCoworkTask":                    "the organization's pages and tasks, which keep their own history",
	"deferCoworkTask":                   "the organization's pages and tasks, which keep their own history",
	"resumeCoworkTask":                  "the organization's pages and tasks, which keep their own history",
	"rememberCoworkPage":                "the organization's pages and tasks, which keep their own history",
	"changeCoworkMemoryPage":            "the organization's pages and tasks, which keep their own history",
	"recordCoworkPageRun":               "the organization's pages and tasks, which keep their own history",
	"changeBotCoworkSharedPage":         "the organization's pages and tasks, which keep their own history",
	"commentBotCoworkSharedPage":        "the organization's pages and tasks, which keep their own history",
	"changeBotCoworkSharedPageComment":  "the organization's pages and tasks, which keep their own history",
	"deleteBotCoworkSharedPageComment":  "the organization's pages and tasks, which keep their own history",
	"beginBotRun":                       "a bot's work, which its own row of bot_runs keeps",
	"sendBotEmail":                      "a bot's work, which its own row of email_sends keeps",
	"renewBotRun":                       "a bot's work, which its own row of bot_runs keeps",
	"endBotRun":                         "a bot's work, which its own row of bot_runs keeps",
	"stopBotRun":                        "a bot's work, which its own row of bot_runs keeps",
	"restartBotRun":                     "a bot's work, which its own row of bot_runs keeps",
	"giveWork":                          "the organization's pages and tasks, which keep their own history",
	"changeWorkItem":                    "the organization's pages and tasks, which keep their own history",
	"createTask":                        "the organization's pages and tasks, which keep their own history",
	"markBotInbox":                      "a bot's marks on its own Inbox change nothing of the organization",
	"changeTask":                        "the organization's pages and tasks, which keep their own history",
	"deleteTask":                        "the organization's pages and tasks, which keep their own history",
	"giveTaskToMyBot":                   "the organization's pages and tasks, which keep their own history",
	"takeTaskFromMyBot":                 "the organization's pages and tasks, which keep their own history",
	"setTaskReaders":                    "the organization's pages and tasks, which keep their own history",
	"setTaskHelpers":                    "the organization's pages and tasks, which keep their own history",
	"moveTask":                          "the organization's pages and tasks, which keep their own history",
	"linkTask":                          "the organization's pages and tasks, which keep their own history",
	"unlinkTask":                        "the organization's pages and tasks, which keep their own history",
	"answerTaskQuestion":                "the organization's pages and tasks, which keep their own history",
	"confirmTask":                       "the organization's pages and tasks, which keep their own history",
	"withdrawTaskQuestion":              "the organization's pages and tasks, which keep their own history",
	"commentTask":                       "the organization's pages and tasks, which keep their own history",
	"changeTaskComment":                 "the organization's pages and tasks, which keep their own history",
	"deleteTaskComment":                 "the organization's pages and tasks, which keep their own history",
}

// Every write of an organization says whether it is a row of
// org_changes, and each recorded route is one the contract has, so an
// operation added later is not left out of the access log unnoticed.
func TestRecordedOperations_DecidesEveryWriteOfAnOrganization(t *testing.T) {
	var doc struct {
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	require.NoError(t, yaml.Unmarshal(garamapi.OpenAPI, &doc))
	written, read := map[string]string{}, map[string]string{}
	for path, methods := range doc.Paths {
		for method, node := range methods {
			into := written
			switch strings.ToUpper(method) {
			case http.MethodGet:
				into = read
			case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			default:
				continue
			}
			var op struct {
				OperationID string `yaml:"operationId"`
			}
			require.NoError(t, node.Decode(&op))
			into[strings.ToUpper(method)+" "+path] = op.OperationID
		}
	}
	recorded := api.RecordedOperations()
	for pattern, id := range recorded {
		assert.Equal(t, written[pattern]+read[pattern], id, "%s is not the contract's", pattern)
	}
	unbuilt := unbuiltOperations(t)
	for pattern, id := range written {
		if _, ok := recorded[pattern]; ok || !strings.Contains(pattern, " /v1/orgs/{org}") {
			continue
		}
		if _, ok := unrecordedOperations[id]; !ok {
			assert.Contains(t, unbuilt, id, "%s says nowhere whether it is recorded", pattern)
		}
	}
}
