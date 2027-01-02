package integration_test

// tableOwners names the package under platform/internal that owns each
// table of the schema (ADR-0467 decision 1), and says of each table what a
// company's download has of it (ADR-0479 decision 3). What package
// document owns is Cowork's, and everything else is the base's.
var tableOwners = map[string]map[string]companyData{
	"account": {
		"account_deletion_ledgers": out(outBook),
		"org_presence":             out(outRunning),
	},
	"agentemail": {
		"email_domains": in(partOrganization),
		"emails": in(partEmail).of("spam, held: an email that is spam, and one that came while its domain was not connected, is out").
			keeping("content_sealed").leaving(map[string]string{"message_digest": "a digest"}),
		"email_attachments":      in(partEmail).leaving(map[string]string{"file_key_sealed": "the key of a stored file"}),
		"email_threads":          in(partEmail),
		"email_thread_ids":       out(outBook),
		"email_thread_parties":   out(outBook),
		"email_object_deletions": out(outRunning),
		"email_take_failures":    out(outRunning),
		"email_address_holders":  in(partOrganization),
		"email_addresses":        in(partOrganization).keeping("name_sealed").leaving(map[string]string{"name_digest": "a digest"}),
		"email_org_states":       out(outKey),
		"email_readers":          in(partOrganization),
		"email_settings":         in(partOrganization),
		"email_connects":         out(outRunning),
	},
	"app": {
		"app_keys":                     out(outKey),
		"app_slugs":                    out(outBook),
		"apps":                         out(outApps),
		"installation_endings":         out(outApps),
		"installations":                out(outApps),
		"instance_contacts":            out(outApps),
		"instance_jtis":                out(outToken),
		"instance_keys":                out(outKey),
		"instance_registration_tokens": out(outToken),
		"instance_tokens":              out(outToken),
		"instance_workload_identities": out(outApps),
		"instances":                    out(outApps),
	},
	"audit": {
		"audit_account_events":    out(outSignIn),
		"audit_bot_reach_changes": in(partRecords),
		"audit_change_events":     in(partRecords),
		"audit_connection_calls":  in(partRecords),
		"org_changes":             in(partRecords).leaving(map[string]string{"session_id": "the sign-in the change was made in"}),
		"audit_connection_events": in(partRecords),
		"audit_connection_tokens": in(partRecords),
		"audit_credential_events": in(partRecords).leaving(map[string]string{"device_grn": "the device somebody used"}),
		"audit_send_events":       out("who wrote to whom and when, which is of the chats that are left out"),
		"audit_skill_events":      in(partRecords),
	},
	"authn": {
		"chat_sign_outs":            out(outSignIn),
		"device_authorizations":     out(outSignIn),
		"email_codes":               out(outSignIn),
		"held_sign_ins":             out(outSignIn),
		"known_browsers":            out(outSignIn),
		"oauth_authorization_codes": out(outSignIn),
		"oauth_states":              out(outSignIn),
		"password_attempts":         out(outSignIn),
		"password_credentials":      out(outSignIn),
		"sessions":                  out(outSignIn),
		"sign_in_addresses":         out(outSignIn),
		"sign_in_grants":            out(outSignIn),
		"sign_up_attempts":          out(outSignIn),
		"user_sign_ins":             out(outSignIn),
	},
	"bot": {
		"bot_access_tokens":           out(outToken),
		"bot_activations":             out(outRunning),
		"bot_assignments":             out(outRunning),
		"bot_availability":            out(outRunning),
		"bot_declaration_changes":     out(outRunning),
		"bot_declaration_heads":       out(outRunning),
		"bot_declaration_ids":         out(outBook),
		"bot_declarations":            in(partOrganization).keeping("object_sealed"),
		"bot_declarations_before_018": out(outBook),
		"bot_enrollment_approvals":    out(outRunning),
		"bot_events":                  out(outRunning),
		"bot_executions":              out(outRunning),
		"bot_identifier_conflicts":    out(outBook),
		"bot_identifiers":             out(outBook),
		"bot_looks":                   in(partOrganization),
		"bot_managed_creations":       out(outRunning),
		"bot_memory_owners":           out("a bot's memory"),
		"bot_model_usage":             out(outRunning),
		"bot_recoveries":              out(outRunning),
		"bot_reports":                 out(outRunning),
		"bot_tokens":                  out(outToken),
		"bot_usage_notices":           out(outRunning),
		"bots":                        in(partOrganization),
		"org_trust_policies":          out("signing keys and certificates that a cluster trusts"),
		"bot_answerers":               in(partOrganization),
	},
	"botplugin": {
		"plugin_references":           in(partOrganization),
		"plugin_registry_credentials": out("a credential for a registry"),
	},
	"botrecord": {
		"bot_switch_offs": in(partOrganization),
		"personal_bots":   out(outOwn),
	},
	"botrun": {
		"bot_run_askers": out(outRunning),
		"bot_run_places": out(outRunning),
		"bot_run_rows":   out(outRunning),
		"bot_runs":       out(outRunning),
	},
	"botwork": {
		"bot_work_names": out("what a bot on a member's computer keeps or does there"),
		"bot_work_pcs":   out("what a bot on a member's computer keeps or does there"),
	},
	"chat": {
		"bot_automations":     out(outChat),
		"bot_chat_cards":      out(outChat),
		"bot_chat_contexts":   out(outChat),
		"bot_chat_forgets":    out(outChat),
		"bot_chat_gone_turns": out(outChat),
		"bot_chat_steps":      out(outChat),
		"bot_chat_turns":      out(outChat),
		"bot_chat_works":      out(outChat),
		"org_chat_reads":      out(outChat),
		"org_chat_settings":   out(outChat),
		"org_messages":        out(outChat),
	},
	"connection": {
		"connection_allowed_bots": in(partOrganization),
		"connection_bots":         in(partOrganization),
		"connection_calls":        out("the arguments and answers of bots' calls, emptied after 30 days; audit_connection_calls keeps that each was made"),
		"connection_flows":        out(outToken),
		"connection_tools":        out("the tools a connected service lists, read again from it"),
		"connections":             in(partOrganization).leaving(map[string]string{"sealed_client_secret": "a secret", "sealed_access_token": "a secret", "sealed_refresh_token": "a secret", "client_id": "of the credential the connection signs in with"}),
	},
	"contact": {
		"contact_intros": in(partOrganization),
	},
	"device": {
		"remote_approvals":     out(outDevice),
		"remote_claims":        out(outDevice),
		"remote_devices":       out(outDevice),
		"remote_envelopes":     out(outDevice),
		"remote_kept_numbers":  out(outDevice),
		"remote_key_documents": out(outDevice),
		"remote_leavings":      out(outDevice),
		"remote_list_entries":  out(outDevice),
		"remote_lists":         out(outDevice),
		"remote_push_tokens":   out(outDevice),
		"remote_reader_tokens": out(outDevice),
		"remote_streams":       out(outDevice),
	},
	// cowork_errand_reads and cowork_errand_pages are kept by triggers
	// that are Cowork's, those on tasks and task_errand_questions among
	// them (ADR-0492).
	"document": {
		"cowork_answers":           in(partTasks).keeping("said"),
		"cowork_blob_pieces":       in(partDocuments).of("blob_id: the pieces follow their file"),
		"cowork_blobs":             in(partDocuments).of("page_id: a file of a page of a bot's memory is out, and so is an upload not finished").keeping("name", "media_type").leaving(map[string]string{"file_key": "a key"}),
		"cowork_block_marks":       out(outRunning),
		"cowork_bot_writes":        out(outRunning),
		"cowork_changes":           out("a page's history; the file has each page as it is"),
		"cowork_comments":          in(partDocuments).of("copy_id: a comment on a person's own copy is out").keeping("body_sealed", "place"),
		"cowork_copies":            out("a person's own page"),
		"cowork_draft_keys":        out(outKey),
		"cowork_errand_answers":    out(outErrand),
		"cowork_errand_events":     out(outErrand),
		"cowork_events":            out(outBook),
		"cowork_errand_pages":      out(outErrand),
		"cowork_errand_questions":  out(outErrand),
		"cowork_errand_reads":      out(outErrand),
		"cowork_errands":           out(outErrand),
		"cowork_files":             in(partDocuments).of("node_id: a file of a page of a bot's memory is out").keeping("data", "data_sealed", "media_type_sealed"),
		"cowork_live_checkpoints":  out(outEditor),
		"cowork_live_states":       out(outEditor),
		"cowork_live_updates":      out(outEditor),
		"cowork_meetings":          out(outChat),
		"cowork_node_versions":     out("a page's history; the file has each page as it is"),
		"cowork_nodes":             in(partDocuments).of("parent_id: a page under a drawer whose reserved is memory is a bot's memory, and is out").keeping("title_sealed", "body_sealed", "properties_sealed", "sheet_sealed", "links_sealed"),
		"cowork_notices":           out(outRead),
		"cowork_object_deletions":  out(outBook),
		"cowork_page_bytes":        out(outBook),
		"cowork_pins":              out(outRead),
		"cowork_publications":      out("a public link, which is a token"),
		"cowork_questions":         in(partTasks).keeping("said"),
		"cowork_room_members":      out(outChat),
		"cowork_room_messages":     out(outChat),
		"cowork_runs":              in(partTasks).keeping("note_sealed"),
		"cowork_shares":            in(partOrganization).of("copy_id: a share of a person's own copy is out"),
		"cowork_task_laters":       out(outRead),
		"cowork_task_moves":        in(partTasks).keeping("said"),
		"cowork_task_page_changes": out(outBook),
		"cowork_task_people":       in(partTasks),
		"cowork_tasks":             in(partTasks),
		"cowork_tasks_unread":      out(outRead),
		"cowork_wakes":             out(outChat),
	},
	"dpop": {
		"dpop_jtis":   out(outSignIn),
		"dpop_nonces": out(outSignIn),
	},
	"identity": {
		"installation_tokens": out(outToken),
	},
	"livechannel": {
		"live_channels": out(outRunning),
	},
	"machine": {
		"machine_authentication_evidence": out(outSignIn),
	},
	"mail": {
		"invitation_mail_sends": out(outBook),
		"mail_suppressions":     out(outBook),
	},
	"keptsecret": {
		"kept_secrets": out(outKey),
	},
	"message": {
		"message_signing_keys": out(outKey),
		"messages":             out(outChat),
	},
	"operator": {
		"operation_authorities":           out(outRunning),
		"operator_assertions":             out(outToken),
		"operator_delegation_controllers": out(outApps),
		"operator_delegations":            out(outApps),
		"operator_identifiers":            out(outBook),
		"operator_keys":                   out(outKey),
		"operator_tokens":                 out(outToken),
		"operators":                       out(outApps),
	},
	"botswitch": {
		"bot_work_settings": in(partOrganization),
	},
	"org": {
		"group_grants":    in(partOrganization),
		"group_members":   in(partOrganization),
		"groups":          in(partOrganization),
		"invitations":     out("an invitation not taken, which keeps only hashes of whom it was for"),
		"org_deletions":   out(outBook),
		"org_members":     in(partOrganization),
		"orgs":            in(partOrganization),
		"project_members": in(partOrganization),
		"projects":        in(partOrganization),
	},
	"orgevent": {
		"org_mail":            out(outChat),
		"org_mail_recipients": out(outChat),
	},
	"orgexport": {
		"org_export_object_deletions": out(outBook),
		"org_export_passed":           out(outExport),
		"org_export_pieces":           out(outExport),
		"org_exports":                 out(outExport),
	},
	"orgfence": {
		"org_fences":        out(outRunning),
		"org_marks":         out(outRunning),
		"org_policy_writes": out(outRunning),
	},
	"orgservice": {
		"org_services":     in(partOrganization),
		"service_erasures": out(outBook),
	},
	"photo": {
		"user_photos": out(outOwn),
	},
	"policyfeed": {
		"policy_feed":   out(outRunning),
		"policy_outbox": out(outRunning),
	},
	"presence": {
		"org_work_items":   out(outRunning),
		"presence_runners": out(outRunning),
		"presence_states":  out(outRunning),
	},
	"preview": {
		"preview_sessions": out(outRunning),
	},
	"product": {
		"product_items":        out(outShop),
		"product_moves":        out(outShop),
		"product_process_next": out(outShop),
		"product_processes":    out(outShop),
		"products":             out(outShop),
		"store_files":          out(outShop),
		"store_order_messages": out(outShop),
		"store_orders":         out(outShop),
	},
	"registration": {
		"registered_bot_access_traces": out("what a member's own computer told of its bot"),
		"registered_bot_credentials":   out("a credential of a bot"),
		"registered_bot_mail":          out(outChat),
		"registered_bots": in(partOrganization).keeping("soul_sealed").leaving(map[string]string{
			"trace_full_at": "of what a member's own computer told, which is out",
		}),
	},
	"seal": {
		"cowork_space_keys": out(outKey),
	},
	"staffaccess": {
		"staff_grants":       in(partRecords).keeping("reason").leaving(map[string]string{"made_in": "the database's own number of the transaction it was made in"}),
		"staff_grant_scopes": in(partRecords),
		"staff_reads":        in(partRecords).leaving(map[string]string{"staff_grn": "an account of garam's own"}),
	},
	"seat": {
		"bot_seat_mail":           out(outChat),
		"bot_seat_moves":          in(partRecords),
		"bot_seat_request_rights": out("a step of a request or a task of a seat; what changed is in bot_seat_moves"),
		"bot_seat_requests":       out("a step of a request or a task of a seat; what changed is in bot_seat_moves"),
		"bot_seat_rights":         in(partOrganization),
		"bot_seat_roles":          in(partOrganization),
		"bot_seat_task_left":      out("a step of a request or a task of a seat; what changed is in bot_seat_moves"),
		"bot_seat_task_moves":     out("a step of a request or a task of a seat; what changed is in bot_seat_moves"),
		"bot_seat_teams":          in(partOrganization),
		"bot_seat_terms":          in(partOrganization).keeping("instructions_sealed"),
		"bot_seats":               in(partOrganization),
	},
	"skill": {
		"org_skill_acceptances": in(partOrganization),
		"org_skill_versions":    in(partOrganization).keeping("name", "summary", "body").leaving(map[string]string{"source_sha256": "a digest"}),
		"org_skills":            in(partOrganization),
	},
	"slackapp": {
		"slack_channel_bots": out("which channels of Slack a bot has, of which a private one is told of to who is in it alone"),
		"slack_channels":     out("Slack's IDs of its channels, and for a minute what Slack said of them"),
		"slack_events":       out(outBook),
		"slack_link_tries":   out(outToken),
		"slack_people":       out("which Slack account a member linked, which that member alone is told; that one was linked is in org_changes"),
		"slack_pictures":     out("the addresses that Slack reads bots' pictures at"),
		"slack_workspaces":   in(partOrganization),
	},

	"task": {
		"inbox_rows":            out(outRunning),
		"task_answers":          in(partTasks).keeping("said"),
		"task_errand_answers":   out(outErrand),
		"task_errand_events":    out(outErrand),
		"task_errand_questions": out(outErrand),
		"task_errands":          out(outErrand),
		"task_changes":          out("a task's history of edits; the file has each task as it is"),
		"task_comments":         in(partTasks).keeping("said"),
		"task_links":            in(partTasks),
		"task_moves":            in(partTasks).keeping("said"),
		"task_moving":           out(outBook),
		"task_held":             out(outBook),
		"task_move_unopened":    out(outBook),
		"task_move_forbidden":   out(outBook),
		"notice_moving":         out(outBook),
		"task_gone":             out(outBook),
		"task_gone_comments":    out(outBook),
		"task_people":           in(partTasks),
		"task_questions":        in(partTasks).keeping("said"),
		"tasks": in(partTasks).keeping("head", "text").leaving(map[string]string{
			"confirmed_by":      "who let a bot go on with it, which is no part of the task as it is read",
			"confirmed_version": "the version they saw, which says nothing without them",
		}),
	},
	"directmessage": {
		"direct_messages": out(outChat),
	},
	"teammail": {
		"team_mail": out(outChat),
	},
	"user": {
		"users": in(partOrganization).of("grn: the people org_members names for the organization").leaving(map[string]string{"preferences": "a person's own settings"}),
	},
	"watch": {
		"bot_watches": out(outRunning),
	},
	"webhook": {
		"webhook_requests": out(outOwn),
		"webhooks":         out(outOwn),
	},
}

// The reasons more than one table is out for.
const (
	outChat    = "chats and messages are left out"
	outExport  = "the file itself, and how it is made"
	outRunning = "the state of a process or a delivery, not something the company made"
	outDevice  = "of a person's own devices"
	outErrand  = "what an errand's bot asked its owner alone, and the run that asked"
	outEditor  = "the editor's state; the page's text is in cowork_nodes"
	outApps    = "apps and what they run on are not in what garam ADR-0484 names"
	outShop    = "garam's store is not in what garam ADR-0484 names"
	outBook    = "bookkeeping of garam's own"
	outSignIn  = "how a person signs in"
	outKey     = "a key"
	outToken   = "a token or what one is checked by"
	outOwn     = "a person's own, of no organization"
	outRead    = "what a person has read, pinned or put off"
)
