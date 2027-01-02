package integration_test

// Every stored field that can hold a person, words or bytes, by what the
// erasing of an account does with it (garam ADR-0420 decisions 8 and 14).
// A column added by a migration is written into one of the three lists,
// and TestAccountErasing_AnswersForEveryColumn fails until it is.

// columnsErased are of the person alone: their rows go, or the column
// is emptied.
const columnsErased = `
bot_automations: maker_grn words
bot_chat_cards: person_grn sealed
bot_chat_contexts: person_grn
bot_chat_steps: step_id parent_id state words output
bot_chat_works: name
bot_work_names: entry_id owner_grn bot_grn state name_sealed
bot_work_pcs: owner_grn
bot_memory_owners: owner_grn bot_grn
bot_seat_mail: person_grn from_bot_grn body body_sealed
bot_seats: pc_id pc_name bot_grn
bot_switch_offs: bot_grn
connection_flows: user_grn state_hash sealed_verifier
    sealed_client_secret
inbox_rows: owner_grn
connections: connected_by sealed_client_secret sealed_access_token
    sealed_refresh_token
contact_intros: entry_grn about
cowork_copies: owner_grn name body name_sealed body_sealed source
cowork_draft_keys: user_grn draft_key
cowork_errand_pages: owner_grn
cowork_errands: bot_name bot_look
cowork_events: reader_grn
task_errands: bot_name bot_look
cowork_notices: user_grn
cowork_room_members: member_grn
cowork_shares: recipient_grn
cowork_space_keys: user_grn owner_grn wrapped
cowork_task_laters: user_grn
device_authorizations: user_grn device_code_hash user_code_hash
    client_name decision
group_members: member_grn
kept_secrets: for_grn bot_grn answer
chat_sign_outs: user_grn value_hash session_hash
held_sign_ins: token_hash kind value_hash former_grn nickname address_hash
    return_path
known_browsers: token_hash kind value_hash
oauth_authorization_codes: code_hash client_id redirect_uri
    code_challenge nonce scope
org_chat_reads: reader_grn
org_chat_settings: owner_grn name name_sealed
org_mail_recipients: user_grn
org_skill_acceptances: bot_grn accepted_by
org_members: user_grn role
org_presence: participant_grn status
password_credentials: user_grn verifier
personal_bots: owner_grn grn name pc pc_name display_name look ai_engine ai_model
presence_runners: owner_grn runner
presence_states: participant_grn runner
preview_sessions: user_grn token_hash code_hash
project_members: member_grn
registered_bot_access_traces: bot_grn actor target
registered_bot_credentials: bot_grn token_hash
registered_bot_mail: person_grn from_bot_grn bot_grn body body_sealed
registered_bots: owner_grn grn name soul soul_sealed engine company model job look
remote_approvals: owner_grn approval_id listed_offer listed_signature
    new_commitment new_offer new_signature proof
remote_claims: owner_grn device_id
remote_devices: owner_grn device_id identity_key approval_key
remote_envelopes: owner_grn recipient_id sender_id head signature
    ciphertext
remote_kept_numbers: owner_grn recipient_id sender_id
remote_key_documents: owner_grn device_id document signature
remote_leavings: owner_grn device_id document signature
remote_push_tokens: owner_grn device_id token token_hash
remote_reader_tokens: owner_grn device_id token_hash
remote_list_entries: owner_grn hash document signature
remote_lists: owner_grn list_id hash
remote_streams: owner_grn device_id
sessions: user_grn token_hash kind name refresh_hash cnf_jkt device_name
    previous_refresh_hash
sign_in_addresses: user_grn address_hash
sign_in_grants: sealed_token
slack_channel_bots: bot_grn
slack_channels: unnamed_bot
slack_link_tries: user_grn session_id state_hash nonce_hash
slack_people: slack_user user_grn name rooms
slack_words: user_grn said
team_mail: writer_grn for_grn holder_grn via_contact
user_photos: user_grn photo_key
user_sign_ins: user_grn kind value_hash address_hash
users: grn nickname preferences policies
webhook_requests: signature event_sealed body_sealed
webhooks: bot_grn secret_sealed
org_changes: session_id item_name before after
email_readers: reader_grn
bot_answerers: person_grn
`

// columnsKept may hold the person's GRN, or words somebody wrote that
// name them. They stay with the organization, or for as long as the
// record they are in, and nothing beside the GRN says whose it is.
const columnsKept = `
emails: content_sealed
email_sends: content_sealed asked_by
email_send_attachments: what_sealed
audit_account_events: subject_grn
audit_bot_reach_changes: actor_grn
audit_change_events: subject_grn
audit_connection_calls: bot_grn askers allowed_by
audit_connection_events: actor
audit_credential_events: owner_grn
audit_send_events: sender_grn recipient_grn owner_grn
bot_declaration_changes: object object_sealed
bot_declarations: object object_sealed
bot_identifiers: grn
bot_managed_creations: controller_grn
bot_run_askers: who_grn
bot_seat_moves: by_grn about_grn bot_grn
bot_seat_requests: member_grn by_grn bot_grn pc_id
bot_seat_roles: by_grn bot_grn
bot_seat_task_left: giver_grn
bot_seat_task_moves: by_grn to_bot
bot_seat_terms: written_by name job instructions instructions_sealed sealed_for
bot_seats: keeper_grn unread_bot
connection_allowed_bots: bot_grn
connection_bots: bot_grn set_by
connection_calls: bot_grn askers answered_by allowed_by asked answered
contact_intros: written_by
cowork_answers: by_grn said
cowork_blobs: started_by name
cowork_block_marks: bot_grn
cowork_bot_writes: bot_grn
cowork_changes: by_grn cause_principal note was
cowork_comments: author_grn resolved_by body body_sealed
cowork_copies: editor_grn
cowork_errand_answers: said
cowork_errand_events: owner_grn bot_grn let_readers
cowork_errand_pages: readers
cowork_errand_questions: owner_grn said
cowork_errand_reads: bot_grn
cowork_errands: owner_grn bot_grn
cowork_files: data data_sealed
cowork_live_checkpoints: state
cowork_live_states: state state_sealed
cowork_live_updates: editor_grn data data_sealed
cowork_meetings: note_taker started_by
cowork_node_versions: editor_grn title body properties sheet
    title_sealed body_sealed properties_sealed sheet_sealed name
cowork_nodes: author_grn editor_grn title body properties sheet
    title_sealed body_sealed properties_sealed sheet_sealed
cowork_notices: by_grn bot_grn
cowork_publications: published_by
cowork_questions: by_grn said
cowork_room_messages: sender_grn body body_sealed
cowork_runs: bot note note_sealed
cowork_shares: shared_by
cowork_task_moves: by_grn said
cowork_task_people: who_grn
cowork_wakes: who who_sealed
email_codes: flow_hash code_hash address_hash count_hash client network
group_grants: granted_by
groups: contact_grn
installations: created_by
instances: created_by
invitations: created_by accepted_by email_hash
mail_suppressions: address_hash
messages: sender_grn recipient_grn body body_sealed
operation_authorities: actor_grn
operator_delegation_controllers: controller_grn
operator_delegations: granted_by
operator_keys: issued_by
operators: registered_by
org_chat_reads: conversation
org_chat_settings: conversation
org_deletions: member_grns
org_exports: asked_by
direct_messages: sender_grn recipient_grn body_sealed
org_mail: sender_grn subject body subject_sealed body_sealed
org_messages: sender_grn recipient_grn body body_sealed request_id
org_services: changed_by
bot_work_settings: changed_by
orgs: bot_work_changed_by
org_deletions: erasing_by
service_erasures: subject_grn
org_work_items: assignee_grn given_by_grn title context
password_attempts: client network holder name
org_marks: entity_id
policy_outbox: entity_id
product_items: title content content_sealed
product_moves: actor_grn
product_processes: owner_grn
products: manager_grn promotion_title promotion_summary promotion_intro
remote_approvals: way adds
remote_devices: kind role
remote_envelopes: class
remote_push_tokens: platform language
sign_up_attempts: client network
org_skill_versions: applied_by name summary body
org_skills: changed_by
slack_answers: bot_grn said
slack_calls: user_grn bot_grn
slack_notices: slack_user
slack_threads: bot_grn
slack_words_given: bot_grn
staff_grants: allowed_by ended_by reason
staff_reads: staff_grn staff_name
store_files: owner_grn name data
store_order_messages: author_grn body body_sealed
store_orders: placed_by_grn for_grn title request result request_sealed result_sealed
team_mail: team_name body body_sealed
task_answers: by_grn said
task_changes: by_grn asked_for
task_comments: by_grn said asked_for
task_errand_answers: said
task_errand_events: owner_grn bot_grn let_readers
task_errand_questions: owner_grn said
task_errands: owner_grn bot_grn
task_moves: by_grn said
task_people: who_grn
task_questions: by_grn said
tasks: head text confirmed_by
org_changes: actor_grn owner_grn asked_by item member_grn made
connections: account
email_domains: connected_by
email_connects: by_grn
`

// columnsOfNobody say nothing of a person: they name an organization, a
// cluster, an app or another object, or are of a fixed set of words.
const columnsOfNobody = `
kept_secrets: org_grn operation of_grn
app_keys: app_grn kid public_jwk
app_slugs: slug
apps: grn slug org_grn name description visibility requested_actions
    instances delivery machine_operations issuer_audiences fixed_policies
    review_actions rejection_reason
audit_account_events: change sign_in_kind
audit_bot_reach_changes: org_grn bot_internet bot_hosts
audit_change_events: org_grn change role_before role_after
audit_connection_events: org_grn connection event
audit_connection_tokens: org_grn instance_grn bot_grn sandbox_namespace
    sandbox_name sandbox_uid connection outcome
audit_credential_events: org_grn credential action outcome reason serial
    device_grn audience subject_grn
audit_send_events: sender_org recipient_org decision message_id
audit_skill_events: org_grn event
bot_access_tokens: token_hash serial bot_grn audience_grn assignee_grn
bot_activations: bot_grn request_id generation audience_grn grant_id
    operation_ref ended_reason
bot_assignments: bot_grn assignee_grn
bot_availability: bot_id status reason reported
bot_automations: org_grn bot_grn every at_time time_zone off_because
bot_waits: org_grn bot_grn words
bot_chat_cards: org_grn bot_grn kind state revision question_id
bot_chat_contexts: org_grn bot_grn
bot_chat_gone_turns: bot_grn
bot_chat_forgets: org_grn bot_grn
bot_task_conversations: org_grn bot_grn
bot_chat_turns: org_grn bot_grn traceparent claim_holder kind
bot_declaration_changes: instance_grn op declaration_id traceparent
bot_declaration_heads: instance_grn
bot_declaration_ids: id
bot_declarations: id instance_grn kind namespace name traceparent
bot_declarations_before_018: declaration_id spec_class spec_pool template_classes
bot_enrollment_approvals: org_grn request_id placement audience_grn
    operation_ref bot_grn replaced_bot_grn name assignee_grn
    expected_assignee_grn
bot_events: bot_grn kind state previous
bot_executions: bot_grn token_hash
bot_identifier_conflicts: grn claimed_as instance_grn
bot_identifiers: kind
bot_looks: org_grn grn look
bot_managed_creations: bot_grn audience_grn request_id operation_ref
    name
bot_memory_owners: org_grn
bot_model_usage: instance_grn source event_id org_grn bot_id route model
    limit_kind
bot_recoveries: bot_grn request_id operation_ref body_sha256
bot_reports: instance_grn report
bot_run_places: instance_grn bot_grn
bot_runs: org_grn bot_grn kind instance_grn ended conversation
bot_work_settings: org_grn bot_grn
bot_seat_mail: id seat_grn
bot_seat_moves: seat_grn org_grn what request_id
bot_seat_request_rights: request_id right_id kind resource role
bot_seat_requests: id seat_grn began ended_as
bot_seat_rights: id seat_grn kind resource role value
bot_seat_roles: policy_id request_id right_id org_grn resource role
bot_seat_task_left: seat_grn
bot_seat_task_moves: seat_grn org_grn
bot_seat_teams: seat_grn group_grn
bot_seat_terms: seat_grn
bot_seats: grn org_grn state
bot_switch_offs: org_grn
bot_tokens: token_hash instance_grn declaration_id scope jkt
bot_usage_notices: org_grn kind bot_id
bot_watches: id bot_grn
bots: grn org_grn provisioning_state runtime_state name
connection_allowed_bots: org_grn name
connection_bots: org_grn name value
audit_connection_calls: org_grn connection tool outcome reason provider
connection_calls: org_grn connection provider tool state reason digest
connection_flows: org_grn name provider scopes client_id
connections: org_grn name provider scopes status client_id
contact_intros: org_grn
cowork_blob_pieces: org_grn state
cowork_blobs: org_grn state file_key media_type
cowork_block_marks: block
cowork_bot_writes: org_grn
cowork_changes: cause
cowork_comments: place
cowork_draft_keys: org_grn
cowork_errand_events: org_grn state why
cowork_errands: org_grn state over_why run_key stopped_why
cowork_events: org_grn kind link locator
cowork_files: media_type media_type_sealed
cowork_node_versions: kind
cowork_nodes: org_grn kind reserved position links links_sealed
cowork_notices: kind
cowork_object_deletions: org_grn
cowork_page_bytes: org_grn
cowork_pins: org_grn
cowork_publications: org_grn token
cowork_runs: outcome
cowork_shares: role
cowork_space_keys: org_grn
device_authorizations: signed_in_by
dpop_jtis: jkt jti
dpop_nonces: nonce
group_grants: group_grn resource_grn project_grn role
group_members: group_grn
groups: grn org_grn name roles policies parent_grn
inbox_rows: org_grn kind link of_type notice subject company service event_kind locator
installation_endings: org_grn kind app_name owner_grn owner_name
installation_tokens: token_hash installation_grn
installations: grn org_grn app_grn scope project_grns accepted_actions
instance_contacts: instance_grn
instance_jtis: instance_grn jti
instance_keys: instance_grn kid public_jwk
instance_registration_tokens: instance_grn token_hash
instance_tokens: token_hash instance_grn
instance_workload_identities: instance_grn kind issuer subject jwks
instances: grn org_grn name description installation_grn kind
invitation_mail_sends: org_grn
invitations: token_hash org_grn role
live_channels: record relay
machine_authentication_evidence: caller_grn path org_grn
mail_suppressions: reason
message_signing_keys: id public_key sealed_private_key transit_mount
    transit_key
messages: id idempotency_key claim_id claim_holder traceparent author
oauth_states: state_hash return_path
operation_authorities: ref org_grn audience_grn request_id delegation_id
    operation target_grn assignment_epoch body_sha256 token_hash
    request_target destination_grn assignee_grn
operator_assertions: operator_grn jti
operator_delegation_controllers: delegation_id
operator_delegations: id org_grn operator_grn request_id replaces
    operations
operator_identifiers: grn
operator_keys: operator_grn kid algorithm public_jwk
operator_tokens: token_hash operator_grn audience_grn
operators: grn org_grn name description control_endpoint manager_grn
org_chat_reads: org_grn
org_chat_settings: org_grn
org_deletions: org_grn confirmation
org_export_passed: kind item_id on_grn
org_exports: org_grn state file_key
org_fences: org_grn
direct_messages: org_grn request_id
org_mail: org_grn
org_marks: org_grn entity_type
org_policy_writes: org_grn
org_members: org_grn
org_messages: org_grn failure
org_presence: org_grn
org_services: org_grn name
service_erasures: service
org_trust_policies: org_grn policy
org_work_items: org_grn state
org_skill_versions: org_grn source_skill source_sha256 source_author source_repository source_commit source_license source_license_text
org_skills: org_grn teams bots
orgs: grn name cowork_default_role bot_internet bot_hosts
password_attempts: attempt_id
plugin_references: org_grn repository
plugin_registry_credentials: org_grn host sealed
policy_outbox: entity_type set_aside_code set_aside_reason
presence_states: org_grn status
preview_sessions: org_grn bot_id workspace sandbox
product_items: state
product_processes: name
products: org_grn name image_type image kind
project_members: project_grn
projects: grn org_grn name roles policies
registered_bot_access_traces: id
registered_bot_mail: id direction in_reply_to
registered_bots: org_grn state isolation seat_grn
sessions: signed_in_by
sign_up_attempts: attempt_id
slack_answers: org_grn thread
slack_calls: org_grn team_id channel ts
slack_channels: team_id channel name
slack_events: event_id
slack_link_tries: org_grn ended
slack_lines: thread closed answer says ts
slack_notices: team_id channel thread says
slack_people: team_id org_grn
slack_pictures: id team_id look
slack_threads: thread
slack_words: org_grn ts
slack_words_given: org_grn
slack_words_gone: ts
slack_workspaces: team_id org_grn name bot_user
staff_grant_scopes: thing_grn opens
staff_grants: org_grn
staff_reads: org_grn item_grn kind
store_files: role media_type
store_order_messages: side kind
store_orders: maker_org_grn product_name for_kind state deleted_maker
team_mail: id org_grn team_grn direction in_reply_to received via_grn
webhooks: automation
user_photos: id
task_answers: org_grn
task_changes: org_grn via parts
task_comments: org_grn
task_links: org_grn service target locator
task_errand_answers: org_grn
task_errand_events: org_grn state why
task_errand_questions: org_grn
task_errands: org_grn state over_why run_key stopped_why
cowork_errand_pages: org_grn
cowork_errand_reads: org_grn
task_gone: org_grn
task_gone_comments: org_grn
cowork_task_page_changes: org_grn
task_held: org_grn
task_move_unopened: org_grn
task_move_forbidden: org_grn rules
task_moves: org_grn
task_moving: org_grn
task_people: org_grn
task_questions: org_grn
tasks: org_grn
org_changes: org_grn actor_kind operation event kind changed turn_start
    request_id
connection_tools: org_grn name tools
email_domains: org_grn name proof records state changes found
email_threads: org_grn bot_grn
email_thread_ids: org_grn bot_grn id_digest
email_thread_parties: org_grn address_digest
emails: org_grn bot_grn source_id message_digest
email_attachments: org_grn file_key_sealed
email_object_deletions: object org_grn
email_take_failures: source_id org_grn bot_grn
email_sends: org_grn bot_grn state why request_digest service_id
email_send_attachments: org_grn file_key_sealed
email_send_addresses: org_grn bot_grn address_digest returned report
email_returns: org_grn address_digest kind
email_sending_states: org_grn
email_connects: org_grn name
email_org_states: org_grn digest_key_sealed
email_addresses: org_grn kind name_sealed name_digest
email_address_holders: org_grn bot_grn
email_settings: org_grn bot_grn value
email_readers: org_grn bot_grn
bot_answerers: org_grn bot_grn
`
