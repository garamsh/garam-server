package integration_test

// The places that cross the line between the base and Cowork today, each
// with its reason (ADR-0467 decisions 1 and 2). An entry is taken out
// when the place stops crossing, and none is added.

// tableExceptions is, by package and reason, the tables, views and
// functions of the other side a package's queries name.
var tableExceptions = map[string]map[string][]string{
	"account/postgres": {
		"deleting an account takes it out of pages, errands and rooms itself": {
			"cowork_errand_pages", "cowork_errands", "cowork_room_members", "cowork_shares",
		},
	},
	"contact/postgres": {
		"contacts rank by who shared a task": {"cowork_nodes", "cowork_task_people"},
	},
	"org/postgres": {
		"an organization counts its pages, and removing a group or a member mends their shares and managers": {
			"cowork_managers", "cowork_nodes", "cowork_shares",
		},
	},
	"policyfeed/postgres": {
		"the policy bundle is built of pages and shares as of the rest": {
			"cowork_nodes", "cowork_shares", "policy_document_restrict_state",
			"policy_document_share_state", "policy_entity_state",
		},
	},
	"presence/postgres": {
		"presence names the page a bot has in hand": {"cowork_nodes"},
	},
	"seat/postgres": {
		"a seat's permissions name pages by their titles": {"cowork_nodes"},
	},
	"document/postgres": {
		"skills are the base's and are read and written by Cowork": {
			"audit_skill_events", "org_skill_acceptances", "org_skill_versions", "org_skills",
		},
		"pages name and picture people, bots and groups, and ask who is whose": {
			"bot_seats", "cowork_parties", "group_grants", "group_members", "groups",
			"org_members", "orgs", "personal_bots", "placed_bots", "registered_bots",
			"user_photos", "users",
		},
		"a task links a message or a mail, which has to exist": {
			"org_mail", "org_mail_recipients", "org_messages", "registered_bot_mail",
		},
		"an errand runs under its person's session, on the runner their bot is on, once the policy has caught up": {
			"policy_outbox", "presence_states", "sessions",
		},
	},
}

// importExceptions is the packages of the base that import Cowork's, and
// what of it.
var importExceptions = map[string][]string{
	// A bot's delegation names the actions on a page.
	"bot": {"document"},
	// A bot's token for an errand is signed for the run at work.
	"identity": {"document"},
	// An organization's roles name the actions on pages.
	"org": {"document"},
	// A photo is kept in the store the files are.
	"photo": {"document/blob"},
	// A seat's permissions name pages, and giving one shares the page.
	"seat":          {"document"},
	"seat/postgres": {"document", "document/postgres"},
}
