package integration_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// This file says of each column of the schema that can hold text whether
// it holds content, which is what a person or a bot wrote or was told,
// and of each that does whether it is sealed under a space key (ADR-0479
// decision 14). A column sealed is one with a column of its name and
// _sealed beside it, one of sealedInPlace, or one of these.

// sealedOfTheBase are columns of the base that hold sealed values
// themselves, beside those sealedInPlace names.
var sealedOfTheBase = []string{
	"bot_automations.words", "bot_waits.words", "bot_chat_cards.sealed", "bot_chat_steps.output", "bot_chat_steps.words", "bot_chat_works.name", "connection_calls.answered", "connection_calls.asked", "kept_secrets.answer", "org_exports.file_key", "staff_grants.reason", "user_photos.photo_key", "slack_words.said", "slack_answers.said",
}

// sealedOfTheirOwn are the tables with a sealed column that sealedTables
// leaves out, as a test of their own fills each: a person's webhooks and
// what waits at them, the titles of what a bot works on, the
// addresses of an organization's bots, the email that came for and went
// from them and what two people of one say to each other.
var sealedOfTheirOwn = []string{"webhooks", "webhook_requests", "bot_work_names", "email_addresses", "email_org_states", "emails", "email_attachments", "email_sends", "email_send_attachments", "direct_messages"}

// contentInPlaintext are the columns of content that are not sealed, by
// why each is not.
var contentInPlaintext = map[string][]string{
	"a name, which ADR-0479 decision 14 leaves readable":                                {"products.name", "product_processes.name", "slack_channels.name"},
	"what a product says of itself to whoever may buy it":                               {"products.promotion_title", "products.promotion_summary", "products.promotion_intro", "products.image"},
	"a file of an order or a product, a limit of ADR-0480":                              {"store_files.name", "store_files.data"},
	"a work item, which the Cowork's tasks took the place of":                           {"org_work_items.title", "org_work_items.context"},
	"what a person says of themselves or a seat to every member":                        {"contact_intros.about"},
	"a description that whoever may see the thing reads beside its name":                {"apps.description", "instances.description", "operators.description"},
	"why garam's staff refused an app, for its maker":                                   {"apps.rejection_reason"},
	"what an app says its tools do, which the app publishes to whoever connects":        {"connection_tools.tools"},
	"a deployment's own objects of before release 0.18.0, kept to go back by":           {"bot_declarations_before_018.spec_class", "bot_declarations_before_018.spec_pool", "bot_declarations_before_018.template_classes"},
	"what a cluster runs, as its connector reports it":                                  {"bot_reports.report", "bot_availability.reported"},
	"who changed which name or role, which the organization's record of changes is for": {"org_changes.item_name", "org_changes.before", "org_changes.after", "org_changes.changed"},
}

// noContent are the columns that hold none, beside those that
// readableColumns names: who, which, of what kind and in what state, the
// names of things, what a person set, and the keys, codes and tokens,
// which have rules of their own.
const noContent = `
direct_messages: org_grn sender_grn recipient_grn request_id
app_keys: app_grn kid public_jwk
app_slugs: slug
apps: grn slug org_grn name visibility requested_actions instances delivery machine_operations issuer_audiences fixed_policies review_actions
audit_account_events: subject_grn change sign_in_kind
audit_bot_reach_changes: org_grn actor_grn bot_internet bot_hosts
audit_change_events: org_grn subject_grn change role_before role_after
audit_connection_calls: org_grn bot_grn askers connection tool allowed_by outcome reason provider
audit_connection_events: org_grn connection event actor
audit_connection_tokens: org_grn instance_grn bot_grn sandbox_namespace sandbox_name sandbox_uid connection outcome
audit_credential_events: subject_grn org_grn credential action outcome reason serial owner_grn device_grn audience
audit_send_events: sender_grn recipient_grn sender_org recipient_org decision message_id owner_grn
audit_skill_events: org_grn event
bot_access_tokens: token_hash serial bot_grn assignee_grn audience_grn
bot_activations: bot_grn request_id generation audience_grn grant_id operation_ref ended_reason
bot_answerers: org_grn bot_grn person_grn
bot_assignments: bot_grn assignee_grn
bot_availability: bot_id status reason
bot_automations: org_grn bot_grn maker_grn every at_time time_zone off_because
bot_waits: org_grn bot_grn
bot_chat_cards: org_grn bot_grn person_grn kind state revision question_id
bot_chat_contexts: org_grn bot_grn person_grn
bot_chat_forgets: org_grn bot_grn
bot_task_conversations: org_grn bot_grn
bot_chat_gone_turns: bot_grn
bot_chat_steps: step_id parent_id state
bot_chat_turns: org_grn bot_grn traceparent claim_holder kind
bot_declaration_heads: instance_grn
bot_declaration_ids: id
bot_declarations_before_018: declaration_id
bot_enrollment_approvals: org_grn request_id placement audience_grn assignee_grn operation_ref bot_grn replaced_bot_grn expected_assignee_grn name
bot_events: bot_grn kind state previous
bot_executions: bot_grn token_hash
bot_identifier_conflicts: grn claimed_as instance_grn
bot_identifiers: grn kind
bot_looks: grn org_grn look
bot_managed_creations: bot_grn audience_grn controller_grn request_id operation_ref name
bot_memory_owners: bot_grn org_grn owner_grn
bot_model_usage: instance_grn source event_id org_grn bot_id route model limit_kind
bot_recoveries: bot_grn request_id operation_ref body_sha256
bot_reports: instance_grn
bot_run_askers: who_grn
bot_run_places: instance_grn bot_grn
bot_runs: org_grn bot_grn kind instance_grn ended conversation
bot_seat_moves: seat_grn org_grn what by_grn about_grn request_id bot_grn
bot_seat_request_rights: request_id right_id kind resource role
bot_seat_requests: id seat_grn began member_grn by_grn bot_grn pc_id ended_as
bot_seat_rights: id seat_grn kind resource role value
bot_seat_roles: policy_id request_id right_id org_grn bot_grn resource role by_grn
bot_seat_task_left: seat_grn giver_grn
bot_seat_task_moves: seat_grn org_grn to_bot by_grn
bot_seat_teams: seat_grn group_grn
bot_seats: grn org_grn state keeper_grn bot_grn pc_id pc_name unread_bot
bot_switch_offs: bot_grn org_grn
bot_tokens: token_hash instance_grn declaration_id scope jkt
bot_usage_notices: org_grn kind bot_id
bot_watches: id bot_grn
bot_work_names: entry_id owner_grn bot_grn state
bot_work_pcs: owner_grn
bots: grn org_grn provisioning_state runtime_state name
chat_sign_outs: value_hash session_hash user_grn
connection_allowed_bots: org_grn name bot_grn
connection_bots: org_grn name bot_grn value set_by
connection_calls: org_grn bot_grn connection provider tool askers state reason digest answered_by allowed_by
connection_flows: state_hash org_grn name provider scopes user_grn sealed_verifier client_id sealed_client_secret
connection_tools: org_grn name
connections: org_grn name provider scopes connected_by status client_id sealed_client_secret sealed_access_token sealed_refresh_token account
contact_intros: org_grn entry_grn written_by
device_authorizations: device_code_hash user_code_hash client_name decision user_grn signed_in_by
dpop_jtis: jkt jti
dpop_nonces: nonce
email_address_holders: org_grn bot_grn
email_addresses: org_grn kind name_digest
email_attachments: org_grn
email_codes: flow_hash code_hash address_hash count_hash client network
email_connects: org_grn by_grn name
email_domains: org_grn name proof records state changes found connected_by
email_object_deletions: object org_grn
email_org_states: org_grn
email_readers: org_grn bot_grn reader_grn
email_returns: org_grn address_digest kind
email_send_addresses: org_grn bot_grn address_digest returned report
email_send_attachments: org_grn
email_sending_states: org_grn
email_sends: org_grn bot_grn state why request_digest service_id asked_by
email_settings: org_grn bot_grn value
email_take_failures: source_id org_grn bot_grn
email_thread_ids: org_grn bot_grn id_digest
email_thread_parties: org_grn address_digest
email_threads: org_grn bot_grn
emails: org_grn bot_grn source_id message_digest
group_grants: group_grn resource_grn project_grn role granted_by
group_members: group_grn member_grn
groups: grn org_grn name roles policies parent_grn contact_grn
held_sign_ins: token_hash kind value_hash former_grn nickname address_hash return_path
inbox_rows: owner_grn org_grn kind link locator of_type service event_kind company notice subject
installation_endings: org_grn kind app_name owner_grn owner_name
installation_tokens: token_hash installation_grn
installations: grn org_grn app_grn scope project_grns created_by accepted_actions
instance_contacts: instance_grn
instance_jtis: instance_grn jti
instance_keys: instance_grn kid public_jwk
instance_registration_tokens: instance_grn token_hash
instance_tokens: token_hash instance_grn
instance_workload_identities: instance_grn kind issuer subject jwks
instances: grn org_grn created_by name installation_grn kind
invitation_mail_sends: org_grn
invitations: token_hash org_grn role created_by accepted_by email_hash
kept_secrets: org_grn for_grn bot_grn operation of_grn
known_browsers: token_hash kind value_hash
live_channels: record relay
machine_authentication_evidence: caller_grn path org_grn
mail_suppressions: address_hash reason
message_signing_keys: id public_key sealed_private_key transit_mount transit_key
oauth_authorization_codes: code_hash client_id redirect_uri code_challenge nonce scope
oauth_states: state_hash return_path
operation_authorities: ref org_grn audience_grn request_id delegation_id actor_grn operation target_grn assignee_grn assignment_epoch body_sha256
    token_hash request_target destination_grn
operator_assertions: operator_grn jti
operator_delegation_controllers: delegation_id controller_grn
operator_delegations: id org_grn operator_grn request_id replaces operations granted_by
operator_identifiers: grn
operator_keys: operator_grn kid algorithm public_jwk issued_by
operator_tokens: token_hash operator_grn audience_grn
operators: grn org_grn registered_by name control_endpoint manager_grn
org_changes: org_grn actor_kind actor_grn owner_grn asked_by session_id operation event kind item member_grn turn_start request_id made
org_chat_reads: org_grn reader_grn conversation
org_deletions: org_grn confirmation member_grns erasing_by
org_export_passed: kind item_id on_grn
org_exports: org_grn asked_by state
org_fences: org_grn
org_mail_recipients: user_grn
org_marks: org_grn entity_type entity_id
org_members: org_grn user_grn role
org_policy_writes: org_grn
org_presence: org_grn participant_grn status
org_services: org_grn name changed_by
org_trust_policies: org_grn policy
org_work_items: org_grn assignee_grn given_by_grn state
orgs: grn name cowork_default_role bot_internet bot_hosts bot_work_changed_by
bot_work_settings: org_grn bot_grn changed_by
password_attempts: attempt_id client network holder name
password_credentials: user_grn verifier
personal_bots: grn owner_grn name pc pc_name display_name look ai_engine ai_model
plugin_references: org_grn repository
plugin_registry_credentials: org_grn host sealed
policy_outbox: entity_type entity_id set_aside_code set_aside_reason
presence_runners: runner owner_grn
presence_states: runner participant_grn org_grn status
preview_sessions: token_hash code_hash user_grn org_grn bot_id workspace sandbox
product_moves: actor_grn
product_processes: owner_grn
products: org_grn manager_grn image_type kind
project_members: project_grn member_grn
projects: grn org_grn name roles policies
registered_bot_access_traces: id bot_grn actor target
registered_bot_credentials: bot_grn token_hash
remote_approvals: owner_grn approval_id way listed_offer listed_signature new_commitment new_offer new_signature proof adds
remote_claims: owner_grn device_id
remote_devices: owner_grn device_id kind role identity_key approval_key
remote_envelopes: owner_grn recipient_id sender_id class head signature ciphertext
remote_kept_numbers: owner_grn recipient_id sender_id
remote_key_documents: owner_grn device_id document signature
remote_leavings: owner_grn device_id document signature
remote_list_entries: owner_grn hash document signature
remote_lists: owner_grn list_id hash
remote_push_tokens: owner_grn device_id platform token token_hash language
remote_reader_tokens: owner_grn device_id token_hash
remote_streams: owner_grn device_id
service_erasures: subject_grn service
sessions: token_hash user_grn kind name refresh_hash cnf_jkt device_name signed_in_by previous_refresh_hash
sign_in_addresses: user_grn address_hash
sign_in_grants: sealed_token
sign_up_attempts: attempt_id client network
slack_answers: org_grn bot_grn thread
slack_calls: org_grn user_grn bot_grn team_id channel ts
slack_channel_bots: bot_grn
slack_channels: team_id channel unnamed_bot
slack_events: event_id
slack_link_tries: org_grn user_grn session_id state_hash nonce_hash ended
slack_lines: thread closed answer says ts
slack_notices: team_id channel slack_user thread says
slack_people: team_id slack_user org_grn user_grn name rooms
slack_pictures: id team_id look
slack_threads: thread bot_grn
slack_words: org_grn ts user_grn
slack_words_given: org_grn bot_grn
slack_words_gone: ts
slack_workspaces: team_id org_grn name bot_user
staff_grant_scopes: thing_grn opens
staff_grants: org_grn allowed_by ended_by
staff_reads: org_grn staff_grn staff_name item_grn kind
store_files: owner_grn role media_type
user_photos: id user_grn
user_sign_ins: kind value_hash user_grn address_hash
users: grn nickname policies preferences
webhook_requests: signature
webhooks: bot_grn automation
`

// TestContentColumns_EveryTableWithASealedColumnIsSealedOver reads which
// tables hold a column of sealed text beside its plaintext: what a key's
// change, a check and an unsealing go over has each of them.
func TestContentColumns_EveryTableWithASealedColumnIsSealedOver(t *testing.T) {
	rows, err := pool(t).Query(t.Context(), `SELECT DISTINCT table_name FROM information_schema.columns
			JOIN information_schema.tables USING (table_schema, table_name)
		WHERE table_type = 'BASE TABLE' AND table_schema = 'public' AND column_name LIKE '%\_sealed'`)
	require.NoError(t, err)
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	assert.Contains(t, tables, "registered_bots")
	assert.Subset(t, slices.Concat(sealedTables, sealedOfTheirOwn), tables)
}

// TestContentColumns_EachIsSealedOrNamed reads the schema. A column a
// migration adds is in none of the lists above, and fails here until
// somebody says whether it holds content; content that is not sealed is
// then named with why.
func TestContentColumns_EachIsSealedOrNamed(t *testing.T) {
	rows, err := pool(t).Query(t.Context(), `SELECT table_name || '.' || column_name FROM information_schema.columns
			JOIN information_schema.tables USING (table_schema, table_name)
		WHERE table_type = 'BASE TABLE' AND table_schema = 'public'
		  AND ltrim(udt_name, '_') NOT IN ('uuid', 'timestamptz', 'int2', 'int4', 'int8', 'bool', 'date', 'numeric', 'float8', 'interval', 'xid8')`)
	require.NoError(t, err)
	columns, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)

	said := map[string][]string{}
	say := func(column, what string) { said[column] = append(said[column], what) }
	for _, c := range columns {
		if strings.HasSuffix(c, "_sealed") || slices.Contains(columns, c+"_sealed") {
			say(c, "sealed")
		}
	}
	for _, c := range slices.Concat(sealedInPlace, sealedOfTheBase) {
		say(c, "sealed")
	}
	for why, list := range contentInPlaintext {
		assert.NotEmpty(t, why)
		for _, c := range list {
			say(c, "content in plaintext")
		}
	}
	for _, c := range readableColumns {
		say(c, "no content")
	}
	for table, names := range listedColumns(noContent) {
		for _, name := range names {
			say(table+"."+name, "no content")
		}
	}
	for _, c := range columns {
		switch what := said[c]; len(what) {
		case 0:
			assert.Fail(t, "a column nothing is said of", "%s can hold text: seal it, or name it in contentInPlaintext or noContent", c)
		case 1:
		default:
			assert.Fail(t, "a column of two lists", "%s is %s", c, strings.Join(what, " and "))
		}
		delete(said, c)
	}
	assert.Empty(t, said, "each column named is there")
}
