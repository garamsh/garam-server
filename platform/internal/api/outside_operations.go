package api

// gives is what an operation that takes a bot's token does with words
// somebody wrote (ADR-0475 decision 5).
type gives int

const (
	// givesUnkept gives words that garam keeps no mark of, or a token to
	// reach such words with: all of them are marked. An operation that is
	// not in the table is read as one.
	givesUnkept gives = iota
	// givesRows says itself which of what it answers is marked, by
	// [Server.givenOne], [asGiven] or [saysOwn], and [WithOutsideWords] holds
	// back an answer it did not say it of.
	givesRows
	// givesNone gives nobody's words, or those the line says are the
	// organization's own.
	givesNone
)

// botOperations is what each operation that takes the token of a bot
// does, by its route. A test fails for one that is not here.
var botOperations = map[string]gives{
	// A link to what is marked is answered without its words to a run
	// nobody wrote the turn of, and marks any other.
	"POST /v1/orgs/{org}/links/preview": givesRows,
	// Pages, their comments and the bot's memory have the mark.
	"GET /v1/orgs/{org}/cowork/pages":                                    givesRows,
	"POST /v1/orgs/{org}/cowork/pages":                                   givesRows,
	"GET /v1/orgs/{org}/cowork/pages/{page}":                             givesRows,
	"PATCH /v1/orgs/{org}/cowork/pages/{page}":                           givesRows,
	"PATCH /v1/orgs/{org}/cowork/pages/{page}/properties":                givesRows,
	"PUT /v1/orgs/{org}/cowork/pages/{page}/sheet":                       givesRows,
	"POST /v1/orgs/{org}/cowork/pages/{page}/views/{view}/query":         givesRows,
	"GET /v1/orgs/{org}/cowork/pages/{page}/blocks":                      givesRows,
	"GET /v1/orgs/{org}/cowork/pages/{page}/backlinks":                   givesRows,
	"GET /v1/orgs/{org}/cowork/page-search":                              givesRows,
	"GET /v1/orgs/{org}/cowork/page-tree":                                givesRows,
	"GET /v1/orgs/{org}/cowork/templates":                                givesRows,
	"GET /v1/orgs/{org}/cowork/nodes/{node}/file":                        givesRows,
	"GET /v1/orgs/{org}/cowork/nodes/{node}/comments":                    givesRows,
	"POST /v1/orgs/{org}/cowork/nodes/{node}/comments":                   givesRows,
	"PATCH /v1/orgs/{org}/cowork/nodes/{node}/comments/{comment}":        givesRows,
	"POST /v1/orgs/{org}/cowork/uploads/{upload}/finish":                 givesRows,
	"GET /v1/orgs/{org}/cowork/memory-pages/{bot}":                       givesRows,
	"POST /v1/orgs/{org}/cowork/memory-pages/{bot}":                      givesRows,
	"GET /v1/orgs/{org}/cowork/memory-pages/{bot}/{page}":                givesRows,
	"PATCH /v1/orgs/{org}/cowork/memory-pages/{bot}/{page}":              givesRows,
	"POST /v1/orgs/{org}/registered-bots/{bot}/cowork/pages/{page}/runs": givesRows,

	// The deprecated form of the pages.
	"GET /v1/orgs/{org}/cowork/nodes":                                    givesRows,
	"POST /v1/orgs/{org}/cowork/nodes":                                   givesRows,
	"GET /v1/orgs/{org}/cowork/nodes/{node}":                             givesRows,
	"PATCH /v1/orgs/{org}/cowork/nodes/{node}":                           givesRows,
	"GET /v1/orgs/{org}/cowork/nodes/{node}/backlinks":                   givesRows,
	"GET /v1/orgs/{org}/cowork/search":                                   givesRows,
	"GET /v1/orgs/{org}/cowork/tree":                                     givesRows,
	"GET /v1/orgs/{org}/cowork/memory/{bot}":                             givesRows,
	"POST /v1/orgs/{org}/cowork/memory/{bot}":                            givesRows,
	"GET /v1/orgs/{org}/cowork/memory/{bot}/{node}":                      givesRows,
	"PATCH /v1/orgs/{org}/cowork/memory/{bot}/{node}":                    givesRows,
	"POST /v1/orgs/{org}/registered-bots/{bot}/cowork/nodes/{node}/runs": givesRows,

	// Tasks, their questions and comments have the mark.
	"GET /v1/orgs/{org}/tasks":                                       givesRows,
	"GET /v1/orgs/{org}/bots/{bot}/tasks":                            givesRows,
	"GET /v1/orgs/{org}/bots/{bot}/inbox":                            givesRows,
	"GET /v1/orgs/{org}/tasks/{task}":                                givesRows,
	"PATCH /v1/orgs/{org}/tasks/{task}":                              givesRows,
	"POST /v1/orgs/{org}/tasks":                                      givesRows,
	"PUT /v1/orgs/{org}/tasks/{task}/readers":                        givesRows,
	"GET /v1/orgs/{org}/tasks/{task}/moves":                          givesRows,
	"POST /v1/orgs/{org}/tasks/{task}/moves":                         givesRows,
	"POST /v1/orgs/{org}/tasks/{task}/links":                         givesRows,
	"DELETE /v1/orgs/{org}/tasks/{task}/links":                       givesRows,
	"GET /v1/orgs/{org}/tasks/{task}/questions":                      givesRows,
	"POST /v1/orgs/{org}/tasks/{task}/questions/{question}/answer":   givesRows,
	"POST /v1/orgs/{org}/tasks/{task}/questions/{question}/withdraw": givesRows,
	"GET /v1/orgs/{org}/tasks/{task}/comments":                       givesRows,
	"POST /v1/orgs/{org}/tasks/{task}/comments":                      givesRows,
	"PATCH /v1/orgs/{org}/tasks/{task}/comments/{comment}":           givesRows,

	// What bots finished and what waits gives a task to who is in it.
	"GET /v1/orgs/{org}/work/waiting":              givesRows,
	"GET /v1/orgs/{org}/bots/{bot}/finished-tasks": givesRows,
	// What a connected service answers is outside words, and a run
	// nobody wrote the turn of is given it (ADR-0477 decision 6). A
	// tool's name, description and schema come from a provider the
	// deployment named and mark no run.
	"GET /v1/orgs/{org}/bots/{bot}/connection-tools":        givesNone,
	"POST /v1/orgs/{org}/bots/{bot}/connection-calls":       givesRows,
	"GET /v1/orgs/{org}/bots/{bot}/connection-calls/{call}": givesRows,

	// Mail has the mark.
	"GET /v1/orgs/{org}/registered-bots/{bot}/mail": givesRows,

	// These lists are of words without a mark, and say how many they left
	// out.
	"GET /v1/orgs/{org}/registered-bots/{bot}/chat":                                       givesRows,
	"GET /v1/orgs/{org}/registered-bots/{bot}/chat/messages":                              givesRows,
	"GET /v1/orgs/{org}/registered-bots/{bot}/cowork/nodes/{node}/room/messages":          givesRows,
	"GET /v1/orgs/{org}/registered-bots/{bot}/cowork/tasks":                               givesRows,
	"GET /v1/orgs/{org}/registered-bots/{bot}/cowork/notices":                             givesRows,
	"GET /v1/orgs/{org}/registered-bots/{bot}/cowork/shared":                              givesRows,
	"GET /v1/orgs/{org}/registered-bots/{bot}/cowork/shared/{share}/comments":             givesRows,
	"POST /v1/orgs/{org}/registered-bots/{bot}/cowork/shared/{share}/comments":            givesRows,
	"PATCH /v1/orgs/{org}/registered-bots/{bot}/cowork/shared/{share}/comments/{comment}": givesRows,
	"GET /v1/orgs/{org}/cowork/pages/{page}/tasks":                                        givesRows,
	"GET /v1/orgs/{org}/cowork/pages/{page}/questions":                                    givesRows,
	"GET /v1/orgs/{org}/cowork/pages/{page}/task/moves":                                   givesRows,
	"GET /v1/orgs/{org}/products":                                                         givesRows,

	// These writes answer a page by its mark, or what was sent where garam
	// keeps no mark of the rest.
	"POST /v1/orgs/{org}/cowork/nodes/{node}/live/updates":                  givesRows,
	"POST /v1/orgs/{org}/cowork/pages/{page}/live/updates":                  givesRows,
	"PUT /v1/orgs/{org}/cowork/pages/{page}/versions/{version}/name":        givesRows,
	"POST /v1/orgs/{org}/cowork/tasks":                                      givesRows,
	"POST /v1/orgs/{org}/cowork/pages/{page}/task/moves":                    givesRows,
	"POST /v1/orgs/{org}/cowork/pages/{page}/questions/{question}/answer":   givesRows,
	"POST /v1/orgs/{org}/cowork/pages/{page}/questions/{question}/withdraw": givesRows,

	// One thing without a mark each, and a token for what an app brings
	// in.
	"GET /v1/orgs/{org}/cowork/nodes/{node}/live":                      givesUnkept,
	"GET /v1/orgs/{org}/cowork/nodes/{node}/live/stream":               givesUnkept,
	"POST /v1/orgs/{org}/cowork/nodes/{node}/live/since":               givesUnkept,
	"GET /v1/orgs/{org}/cowork/pages/{page}/task":                      givesUnkept,
	"GET /v1/orgs/{org}/registered-bots/{bot}/cowork/shared/{share}":   givesUnkept,
	"PATCH /v1/orgs/{org}/registered-bots/{bot}/cowork/shared/{share}": givesUnkept,
	"GET /v1/orgs/{org}/products/{product}/board":                      givesUnkept,
	"POST /v1/orgs/{org}/product-items":                                givesUnkept,
	"PATCH /v1/orgs/{org}/product-items/{item}":                        givesUnkept,
	"POST /v1/orgs/{org}/product-items/{item}/hand-on":                 givesUnkept,
	"POST /v1/orgs/{org}/product-items/{item}/finish":                  givesUnkept,
	"POST /v1/orgs/{org}/registered-bots/{bot}/connections/token":      givesUnkept,
	"DELETE /v1/orgs/{org}/product-processes/{process}":                givesUnkept,
	"DELETE /v1/orgs/{org}/products/{product}":                         givesUnkept,
	"GET /v1/orgs/{org}/product-limits":                                givesUnkept,
	"GET /v1/orgs/{org}/products/{product}":                            givesUnkept,
	"GET /v1/orgs/{org}/products/{product}/image":                      givesUnkept,
	"GET /v1/orgs/{org}/products/{product}/orders":                     givesUnkept,
	"PATCH /v1/orgs/{org}/products/{product}":                          givesUnkept,
	"POST /v1/orgs/{org}/products":                                     givesUnkept,
	"POST /v1/orgs/{org}/products/{product}/processes":                 givesUnkept,
	"PUT /v1/orgs/{org}/product-limits":                                givesUnkept,
	"PUT /v1/orgs/{org}/product-processes/{process}":                   givesUnkept,
	"PUT /v1/orgs/{org}/products/{product}/promotion":                  givesUnkept,
	"PUT /v1/orgs/{org}/products/{product}/publication":                givesUnkept,
	"GET /v1/orgs/{org}/seat-mail":                                     givesUnkept,

	// These answer no bot's run: a person, an errand or a bot's own
	// credential alone.
	"DELETE /v1/orgs/{org}/cowork/tasks/{page}/errand":     givesUnkept,
	"PUT /v1/orgs/{org}/cowork/tasks/{page}/errand":        givesUnkept,
	"POST /v1/me/errands/{errand}/ask":                     givesUnkept,
	"POST /v1/me/errands/{errand}/hand-back":               givesUnkept,
	"POST /v1/me/errands/{errand}/keep":                    givesUnkept,
	"DELETE /v1/orgs/{org}/skills/{skill}":                 givesUnkept,
	"GET /v1/orgs/{org}/skills":                            givesUnkept,
	"GET /v1/orgs/{org}/skills/{skill}":                    givesUnkept,
	"GET /v1/orgs/{org}/skills/{skill}/current":            givesUnkept,
	"GET /v1/orgs/{org}/skills/{skill}/versions/{version}": givesUnkept,
	"PATCH /v1/orgs/{org}/skills/{skill}":                  givesUnkept,
	"POST /v1/orgs/{org}/skills":                           givesUnkept,
	"POST /v1/orgs/{org}/skills/public":                    givesUnkept,
	"POST /v1/orgs/{org}/skills/{skill}/versions":          givesUnkept,
	"GET /v1/store/orders":                                 givesUnkept,
	"GET /v1/store/orders/{order}":                         givesUnkept,
	"POST /v1/store/products/{product}/orders":             givesUnkept,

	// What a write answers is what was sent, or IDs, versions and states.
	"DELETE /v1/orgs/{org}/cowork/memory/{bot}/{node}":                                     givesNone,
	"DELETE /v1/orgs/{org}/cowork/nodes/{node}/comments/{comment}":                         givesNone,
	"DELETE /v1/orgs/{org}/cowork/uploads/{upload}":                                        givesNone,
	"DELETE /v1/orgs/{org}/registered-bots/{bot}/cowork/shared/{share}/comments/{comment}": givesNone,
	"DELETE /v1/orgs/{org}/tasks/{task}":                                                   givesNone,
	"DELETE /v1/orgs/{org}/tasks/{task}/comments/{comment}":                                givesNone,
	"DELETE /v1/orgs/{org}/seats/{seat}/mail/{mail}":                                       givesNone,
	"GET /v1/orgs/{org}/cowork/uploads/{upload}":                                           givesNone,
	"POST /v1/orgs/{org}/bot-cards":                                                        givesNone,
	"POST /v1/orgs/{org}/cowork/memory-pages/{bot}/moved":                                  givesNone,
	"POST /v1/orgs/{org}/cowork/nodes/{node}/bot-read-checks":                              givesNone,
	"POST /v1/orgs/{org}/cowork/pages/{page}/edits":                                        givesNone,
	"POST /v1/orgs/{org}/cowork/pages/{page}/revert":                                       givesNone,
	"POST /v1/orgs/{org}/cowork/pages/{page}/take-back":                                    givesNone,
	"POST /v1/orgs/{org}/cowork/uploads":                                                   givesNone,
	"PUT /v1/orgs/{org}/cowork/uploads/{upload}/parts/{part}":                              givesNone,
	"POST /v1/orgs/{org}/groups/{group}/mail":                                              givesNone,
	"POST /v1/orgs/{org}/seats/{seat}/mail":                                                givesNone,
	"POST /v1/orgs/{org}/bots/{bot}/email/sends":                                           givesNone,
	"POST /v1/orgs/{org}/registered-bots/{bot}/mail":                                       givesNone,
	"POST /v1/orgs/{org}/registered-bots/{bot}/mail/{mail}/reply":                          givesNone,
	"POST /v1/orgs/{org}/registered-bots/{bot}/mail/{mail}/taking":                         givesNone,
	"POST /v1/orgs/{org}/registered-bots/{bot}/access":                                     givesNone,
	"POST /v1/orgs/{org}/registered-bots/{bot}/chat/messages":                              givesNone,
	"POST /v1/orgs/{org}/registered-bots/{bot}/chat/read":                                  givesNone,
	"POST /v1/orgs/{org}/registered-bots/{bot}/cowork/nodes/{node}/room/messages":          givesNone,
	"POST /v1/orgs/{org}/registered-bots/{bot}/cowork/notices/read":                        givesNone,
	"PUT /v1/orgs/{org}/registered-bots/{bot}/presence":                                    givesNone,

	// A skill is what a person of the organization chose to instruct the bot
	// with.
	"GET /v1/orgs/{org}/bot-skills":         givesNone,
	"GET /v1/orgs/{org}/bot-skills/{skill}": givesNone,

	// The organization's bots, where each stands and how many tasks it
	// finished.
	"GET /v1/orgs/{org}/work/bots": givesNone,

	// Which services the organization has on, and who of its people
	// changed one last.
	"GET /v1/orgs/{org}/services": givesNone,

	// The bot marks its own rows of the Inbox, and is answered nothing.
	"POST /v1/orgs/{org}/bots/{bot}/inbox": givesNone,

	// A bot is answered its own addresses and no email.
	"GET /v1/orgs/{org}/bots/{bot}/email": givesNone,

	// Contacts are the names the organization has of its people, bots, teams
	// and seats.
	"GET /v1/orgs/{org}/contacts":        givesNone,
	"GET /v1/orgs/{org}/contacts/lookup": givesNone,
	"GET /v1/orgs/{org}/contacts/search": givesNone,
}
