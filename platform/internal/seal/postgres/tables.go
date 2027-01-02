package postgres

import (
	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/automation"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/botwait"
	"github.com/garamsh/garam-server/platform/internal/botwork"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/directmessage"
	"github.com/garamsh/garam-server/platform/internal/keptsecret"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/orgevent"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/photo"
	"github.com/garamsh/garam-server/platform/internal/product"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam-server/platform/internal/slackapp"
	slackcall "github.com/garamsh/garam-server/platform/internal/slackapp/call"
	"github.com/garamsh/garam-server/platform/internal/staffaccess"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/teammail"
	"github.com/garamsh/garam-server/platform/internal/webhook"
)

// baseTables are the base's sealed tables.
func baseTables() []Table {
	return []Table{
		// A chat turn's work (ADR-0418), sealed under its conversation's key.
		// These rows stay: nothing before the sealing reads them.
		{
			Name: "bot_chat_works", From: "bot_chat_works t" + ofConversation, Lock: "t", Stays: true,
			Owner: "c.org_grn", Page: "x.id", Key: "t.turn_id", Sub: "0", Row: "t.turn_id::text",
			Columns: []Column{{"name", chat.ColumnWorkName, AsGiven}}, Scope: &seal.Conversations,
		},
		{
			Name: "bot_chat_cards", From: "bot_chat_cards t" + ofConversation, Lock: "t", Stays: true,
			Owner: "c.org_grn", Page: "x.id", Key: "t.id", Sub: "0", Row: "t.id::text",
			Columns: []Column{{"sealed", chat.ColumnCard, AsGiven}}, Scope: &seal.Conversations,
		},
		{
			Name: "bot_chat_steps", From: "bot_chat_steps t" + ofConversation, Lock: "t", Stays: true,
			Owner: "c.org_grn", Page: "x.id", Key: "t.turn_id", Sub: "t.seq", Row: "t.turn_id::text || '/' || t.step_id",
			Columns: []Column{{"words", chat.ColumnStepWords, AsGiven}, {"output", chat.ColumnStepOutput, AsGiven}},
			Scope:   &seal.Conversations,
		},
		// What an organization applied of its skills, which was never in
		// plaintext. A row names its organization, so it is reached when
		// its page is gone.
		{
			Name: "org_skill_versions", From: "org_skill_versions t", Lock: "t", Stays: true,
			Owner: "t.org_grn", Page: "t.page_id", Key: "t.page_id", Sub: "t.version", Row: "t.version::text",
			Columns: []Column{{"name", skill.ColumnVersionName, AsGiven}, {"summary", skill.ColumnVersionSummary, AsGiven}, {"body", skill.ColumnVersionBody, AsGiven}},
		},
		// A person's webhooks and the requests that wait at them, which were
		// never in plaintext.
		{
			Name: "webhooks", From: "webhooks t JOIN personal_bots b ON b.grn = t.bot_grn", Lock: "t", Stays: true,
			Owner: "b.owner_grn", Person: true, Page: "t.id", Key: "t.id", Sub: "0", Row: "t.id::text",
			Columns: []Column{{"secret_sealed", webhook.ColumnSecret, AsGiven}}, Scope: &seal.Webhooks, Unnamed: true,
		},
		{
			Name: "webhook_requests", From: "webhook_requests t JOIN webhooks w ON w.id = t.webhook_id JOIN personal_bots b ON b.grn = w.bot_grn", Lock: "t", Stays: true,
			Owner: "b.owner_grn", Person: true, Page: "t.webhook_id", Key: "t.id", Sub: "0", Row: "t.id::text",
			Columns: []Column{{"event_sealed", webhook.ColumnEvent, AsGiven}, {"body_sealed", webhook.ColumnBody, AsGiven}},
			Scope:   &seal.Webhooks,
		},
		{
			Name: "bot_work_names", From: "bot_work_names t", Lock: "t", Stays: true,
			Owner: "t.owner_grn", Person: true, Page: "t.row_id", Key: "t.row_id", Sub: "0",
			// A name is bound to the owner, the bot and the row.
			Row:     "t.owner_grn || ' ' || t.bot_grn || ' ' || t.row_id::text",
			Columns: []Column{{"name_sealed", botwork.ColumnName, AsGiven}}, Scope: &seal.WorkNames, Unnamed: true,
		},
		// The keys people's photos are sealed with (ADR-0457), which were
		// never in plaintext.
		{
			Name: "user_photos", From: "user_photos t", Lock: "t", Stays: true,
			Owner: "t.user_grn", Person: true, Page: "t.id::uuid", Key: "t.id::uuid", Sub: "0",
			Row:     "t.user_grn || ' ' || t.id",
			Match:   "t.id = replace($1::uuid::text, '-', '')",
			Columns: []Column{{"photo_key", photo.ColumnKey, AsGiven}}, Scope: &seal.Photos, Unnamed: true,
		},
		// The answers kept for a person to take (ADR-0473), which were
		// never in plaintext.
		{
			Name: "kept_secrets", From: "kept_secrets t", Lock: "t", Stays: true,
			Owner: "t.org_grn", Page: "t.id", Key: "t.id", Sub: "0",
			// An answer is bound to what of the row says who takes it,
			// as what and until when.
			Row:     "concat_ws(' ', t.id, t.operation, t.for_grn, t.of_grn, (extract(epoch FROM t.expires_at) * 1000000)::bigint)",
			Columns: []Column{{"answer", keptsecret.ColumnAnswer, AsGiven}}, Scope: &seal.KeptSecrets,
			NeverPlain: true,
		},
		// The key of a company's data as one file. One that ended has
		// none.
		{
			Name: "org_exports", From: "org_exports t", Lock: "t", Stays: true, NeverPlain: true,
			Owner: "t.org_grn", Page: "t.id", Key: "t.id", Sub: "0", Row: "t.org_grn || ' ' || t.id",
			Columns: []Column{{"file_key", orgexport.ColumnKey, AsGiven}}, Scope: &seal.Exports,
		},
		// Why an owner let garam's staff read, which was never in
		// plaintext.
		{
			Name: "staff_grants", From: "staff_grants t", Lock: "t", Stays: true, NeverPlain: true,
			Owner: "t.org_grn", Page: "t.id", Key: "t.id", Sub: "0", Row: "t.org_grn || ' ' || t.id",
			Columns: []Column{{"reason", staffaccess.ColumnReason, AsGiven}}, Scope: &seal.StaffGrants,
		},
		// What people have clusters' bots do at set times, which was never
		// in plaintext.
		{
			Name: "bot_automations", From: "bot_automations t", Lock: "t", Stays: true, NeverPlain: true,
			Owner: "t.org_grn", Page: "t.id", Key: "t.id", Sub: "0", Row: "concat_ws(' ', t.org_grn, t.id, t.bot_grn, t.maker_grn)",
			Columns: []Column{{"words", automation.ColumnWords, AsGiven}}, Scope: &seal.Words,
		},
		// What clusters' bots wait for, which was never in plaintext.
		{
			Name: "bot_waits", From: "bot_waits t", Lock: "t", Stays: true, NeverPlain: true,
			Owner: "t.org_grn", Page: "t.id", Key: "t.id", Sub: "0", Row: "concat_ws(' ', t.org_grn, t.id, t.bot_grn)",
			Columns: []Column{{"words", botwait.ColumnWords, AsGiven}}, Scope: &seal.Words,
		},
		// An organization's tasks, which were never in plaintext.
		{
			Name: "tasks", From: "tasks t", Lock: "t", Stays: true,
			Owner: "t.org_grn", Page: "t.id", Sub: "0", Row: "t.org_grn || ' ' || t.id",
			// An ID is one organization's name for a task, so a row is
			// told by both.
			Key: "t.org_grn || ' ' || t.id", TextKey: true, NeverPlain: true,
			Match:   "(t.org_grn, t.id) = (split_part($1, ' ', 1), split_part($1, ' ', 2)::uuid)",
			Columns: []Column{{"head", task.ColumnHead, AsGiven}, {"text", task.ColumnText, AsGiven}}, Scope: &seal.Tasks,
		},
		// What a bot's call of a connection asked and was answered, which
		// was never in plaintext and is deleted 30 days after it ended.
		{
			Name: "connection_calls", From: "connection_calls t", Lock: "t", Stays: true, NeverPlain: true,
			Owner: "t.org_grn", Page: "t.id", Key: "t.id", Sub: "0", Row: "t.id::text",
			Columns: []Column{{"asked", connection.ColumnCallAsked, AsGiven}, {"answered", connection.ColumnCallAnswered, AsGiven}},
			Scope:   &seal.Messages,
		},
		// What members wrote to bots in Slack, which was never in plaintext
		// and is deleted 3 days after it was written.
		{
			Name: "slack_words", From: "slack_words t", Lock: "t", Stays: true, NeverPlain: true,
			Owner: "t.org_grn", Page: "t.id", Key: "t.id", Sub: "0", Row: "t.id::text",
			Columns: []Column{{"said", slackapp.ColumnSaid, AsGiven}}, Scope: &seal.Messages,
		},
		// What bots answered there, until it is posted.
		{
			Name: "slack_answers", From: "slack_answers t", Lock: "t", Stays: true, NeverPlain: true,
			Owner: "t.org_grn", Page: "t.call_id", Key: "t.call_id", Sub: "0", Row: "t.call_id::text",
			Columns: []Column{{"said", slackcall.ColumnAnswer, AsGiven}}, Scope: &seal.Messages,
		},
		// Messages between two of an organization, which were never in
		// plaintext and are bound to both ends.
		{
			Name: "direct_messages", From: "direct_messages t", Lock: "t", Stays: true, NeverPlain: true, Message: true,
			Owner: "t.org_grn", Page: "t.id", Key: "t.id", Sub: "0", Row: "t.sender_grn || ' ' || t.recipient_grn",
			Columns: []Column{{"body_sealed", directmessage.ColumnBody, AsGiven}}, Scope: &seal.Messages,
		},
		ofTask("task_moves", "id", task.ColumnMove),
		ofTask("task_questions", "id", task.ColumnQuestion),
		ofTask("task_answers", "question_id", task.ColumnAnswer),
		ofTask("task_comments", "id", task.ColumnComment),
		ofTask("task_errand_questions", "id", task.ColumnErrandQuestion),
		ofTask("task_errand_answers", "question_id", task.ColumnErrandAnswer),
		// The addresses of bots' email and the value an organization's
		// digests are keyed by, which were never in plaintext.
		{
			Name: "email_addresses", From: "email_addresses t", Lock: "t", Stays: true, NeverPlain: true,
			Owner: "t.org_grn", Page: "t.id", Key: "t.id", Sub: "0", Row: "t.org_grn",
			Columns: []Column{{"name_sealed", agentemail.ColumnAddress, AsGiven}}, Scope: &seal.Emails,
		},
		{
			Name: "email_org_states", From: "email_org_states t", Lock: "t", Stays: true, NeverPlain: true,
			Owner: "t.org_grn", Page: "t.org_grn", Key: "t.org_grn", TextKey: true, Sub: "0", Row: "t.org_grn",
			Columns: []Column{{"digest_key_sealed", agentemail.ColumnDigestKey, AsGiven}}, Scope: &seal.Emails,
		},
		// The email that came for bots. An attachment's row is told by its
		// email and its number.
		{
			Name: "emails", From: "emails t", Lock: "t", Stays: true, NeverPlain: true,
			Owner: "t.org_grn", Page: "t.id", Key: "t.id", Sub: "0", Row: "t.org_grn",
			Columns: []Column{{"content_sealed", agentemail.ColumnEmail, AsGiven}}, Scope: &seal.Emails,
		},
		{
			Name: "email_attachments", From: "email_attachments t", Lock: "t", Stays: true, NeverPlain: true,
			Owner: "t.org_grn", Page: "t.email_id::text", TextKey: true, Sub: "0",
			Key: "t.email_id || ' ' || t.number", Row: "t.org_grn || ' ' || t.number",
			Match:   "(t.email_id, t.number) = (split_part($1, ' ', 1)::uuid, split_part($1, ' ', 2)::integer)",
			Columns: []Column{{"file_key_sealed", agentemail.ColumnFileKey, AsGiven}}, Scope: &seal.Emails,
		},
		{
			Name: "email_sends", From: "email_sends t", Lock: "t", Stays: true, NeverPlain: true,
			Owner: "t.org_grn", Page: "t.key", Key: "t.key", Sub: "0", Row: "t.org_grn",
			Columns: []Column{{"content_sealed", agentemail.ColumnSend, AsGiven}}, Scope: &seal.Emails,
		},
		{
			Name: "email_send_attachments", From: "email_send_attachments t", Lock: "t", Stays: true, NeverPlain: true,
			Owner: "t.org_grn", Page: "t.send_key::text", TextKey: true, Sub: "0",
			Key: "t.send_key || ' ' || t.number", Row: "t.org_grn || ' ' || t.number",
			Match: "(t.send_key, t.number) = (split_part($1, ' ', 1)::uuid, split_part($1, ' ', 2)::integer)",
			Columns: []Column{
				{"what_sealed", agentemail.ColumnSendAttachment, AsGiven},
				{"file_key_sealed", agentemail.ColumnSendFileKey, AsGiven},
			}, Scope: &seal.Emails,
		},
		ofMessages("org_messages", "t.sender_grn || ' ' || t.recipient_grn", Col("body", chat.ColumnMessage, AsText)),
		ofMessages("org_chat_settings", "''", Col("name", chat.ColumnChatName, AsText)),
		ofMail("registered_bot_mail", "bot_grn"),
		ofMail("bot_seat_mail", "seat_grn"),
		{
			Name: "team_mail", From: "team_mail t", Lock: "t", Message: true,
			Owner: "t.org_grn", Page: "t.id::uuid", Key: "t.id::uuid", Sub: "0", Row: "''",
			Match:   "t.id = $1::uuid::text",
			Columns: []Column{{"body", teammail.ColumnBody, AsText}}, Scope: &seal.Messages,
		},
		ofMessages("org_mail", "''", Col("subject", orgevent.ColumnSubject, AsText), Col("body", orgevent.ColumnBody, AsText)),
		{
			// A completed message has no body and is at version 0.
			Name: "messages", From: "(SELECT * FROM messages WHERE completed_at IS NULL) t", Lock: "t", Message: true,
			Owner: "'grn:root/iam/org/' || grn_org(t.recipient_grn)", Page: "t.id::uuid", Key: "t.id::uuid", Sub: "0", Row: "''",
			Match:   "t.id = replace($1::uuid::text, '-', '')",
			Columns: []Column{{"body", message.ColumnBody, AsText}}, Scope: &seal.Messages,
		},
		{
			// A registration of before has no SOUL.
			Name: "registered_bots", From: "(SELECT * FROM registered_bots WHERE soul IS NOT NULL) t", Lock: "t", Word: true,
			Owner: "t.org_grn", Page: "t.grn", Key: "t.grn", TextKey: true, Sub: "0", Row: "''",
			Columns: []Column{{"soul", registration.ColumnInstructions, AsText}}, Scope: &seal.Words,
		},
		{
			// What the database copied from a registration was sealed for
			// the bot, and every other text for its seat and version.
			Name: "bot_seat_terms", From: "bot_seat_terms t JOIN bot_seats s ON s.grn = t.seat_grn", Lock: "t", Word: true,
			Owner: "s.org_grn", Page: "coalesce(t.sealed_for, t.seat_grn || ' ' || t.version)", Key: "t.seat_grn", TextKey: true,
			Sub: "t.version", Row: "''",
			Columns: []Column{{"instructions", registration.ColumnInstructions, AsText}}, Scope: &seal.Words,
		},
		ofDeclarations("bot_declarations", "t.id", "t.id", "0", "NOT tombstoned"),
		ofDeclarations("bot_declaration_changes", "t.declaration_id", "t.instance_grn", "t.seq", "op = 'apply'"),
		ofOrders("store_orders", "store_orders o", "o.*", "''", true, Col("request", product.ColumnRequest, AsText), Col("result", product.ColumnResult, AsText)),
		ofOrders("store_orders", "store_orders o", "o.*", "''", false, Col("request", product.ColumnRequest, AsText), Col("result", product.ColumnResult, AsText)),
		ofOrders("store_order_messages", "store_order_messages m JOIN store_orders o ON o.id = m.order_id", "m.*", "t.order_id::text", true, Col("body", product.ColumnMessage, AsText)),
		ofOrders("store_order_messages", "store_order_messages m JOIN store_orders o ON o.id = m.order_id", "m.*", "t.order_id::text", false, Col("body", product.ColumnMessage, AsText)),
		{
			Name: "product_items", From: "product_items t JOIN products p ON p.id = t.product_id", Lock: "t", Word: true,
			Owner: "p.org_grn", Page: "t.id", Key: "t.id", Sub: "0", Row: "''",
			Columns: []Column{{"content", product.ColumnContent, AsText}}, Scope: &seal.Words,
		},
	}
}

// ofDeclarations answers the description of a table of what is declared
// for clusters' bots, of which those that hold an object are sealed.
func ofDeclarations(name, page, key, sub, held string) Table {
	return Table{
		Name: name, From: "(SELECT * FROM " + name + " WHERE " + held + ") t JOIN instances i ON i.grn = t.instance_grn", Lock: "t", Word: true,
		Owner: "i.org_grn", Page: page, Key: key, TextKey: true, Sub: sub, Row: "t.instance_grn",
		Columns: []Column{{"object", bot.ColumnDeclared, AsObject}}, Scope: &seal.Words,
	}
}

// ofOrders answers the description of a table of the words of orders, o
// in from: of the rows under a person's key, or under an organization's.
func ofOrders(name, from, kept, row string, person bool, columns ...Column) Table {
	const owner = "order_key_owner(o.placed_by_grn, o.maker_org_grn, o.with_maker)"
	whose := "grn_type(" + owner + ") = 'user'"
	if !person {
		whose = "NOT (" + whose + ")"
	}
	return Table{
		Name: name, From: "(SELECT " + kept + ", " + owner + " AS key_owner FROM " + from + " WHERE " + whose + ") t", Lock: "t", Word: true,
		Owner: "t.key_owner", Person: person, Page: "t.id", Key: "t.id", Sub: "0", Row: row, Columns: columns, Scope: &seal.Words,
	}
}

// ofTask answers the description of a table of what was said of a task:
// each row is told by its task and the ID in the column id, and is sealed
// under its task's key.
func ofTask(name, id, bound string) Table {
	return Table{
		Name: name, From: name + " t", Lock: "t", Stays: true, NeverPlain: true,
		Owner: "t.org_grn", Page: "t.task_id", Sub: "0", Row: "t.org_grn || ' ' || t." + id + "::text",
		Key: "t.org_grn || ' ' || t.task_id::text || ' ' || t." + id + "::text", TextKey: true,
		Match: "(t.org_grn, t.task_id, t." + id + ") = " +
			"(split_part($1, ' ', 1), split_part($1, ' ', 2)::uuid, split_part($1, ' ', 3)::uuid)",
		Columns: []Column{{"said", bound, AsGiven}}, Scope: &seal.Tasks,
	}
}
