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
	"GET /v1/orgs/{org}/page-tasks":                                  givesRows,
	"PATCH /v1/orgs/{org}/tasks/{task}":                              givesRows,
	"POST /v1/orgs/{org}/tasks":                                      givesRows,
	"PUT /v1/orgs/{org}/tasks/{task}/readers":                        givesRows,
	"PUT /v1/orgs/{org}/tasks/{task}/helpers":                        givesRows,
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

	// An automation's words are its maker's own, or the bot's in a turn of
	// the maker's with no words from outside in it.
	"GET /v1/orgs/{org}/bots/{bot}/automations":                givesNone,
	"POST /v1/orgs/{org}/bots/{bot}/automations":               givesNone,
	"GET /v1/orgs/{org}/bots/{bot}/automations/{automation}":   givesNone,
	"PATCH /v1/orgs/{org}/bots/{bot}/automations/{automation}": givesNone,

	// A wait's note bears the mark of the run that made it. What is made
	// is answered as it was sent.
	"GET /v1/orgs/{org}/bots/{bot}/waits":           givesRows,
	"POST /v1/orgs/{org}/bots/{bot}/waits":          givesNone,
	"DELETE /v1/orgs/{org}/bots/{bot}/waits/{wait}": givesNone,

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
	"GET /v1/orgs/{org}/bots/{bot}/email/threads":                                          givesRows,
	"GET /v1/orgs/{org}/bots/{bot}/email/threads/{thread}":                                 givesRows,
	"GET /v1/orgs/{org}/bots/{bot}/email/sends":                                            givesRows,
	"GET /v1/orgs/{org}/bots/{bot}/email/sends/{send}":                                     givesRows,
	"GET /v1/orgs/{org}/bots/{bot}/email/sends/{send}/attachments/{attachment}":            givesRows,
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

// holds is what keeps an operation to who asked in a bot's run (ADR-0475
// decision 6).
type holds int

const (
	// heldByOwner is the zero value, so that an operation not in the table
	// is refused where others asked.
	heldByOwner holds = iota
	heldByPolicy
	heldByTask
	heldByNothing
)

// heldOperations says of each of [botOperations] what keeps it. A test
// fails for one that is not here.
var heldOperations = map[string]holds{
	// A task's party rule decides, which the store asks of who asked.
	"POST /v1/orgs/{org}/links/preview":                              heldByTask,
	"GET /v1/orgs/{org}/tasks":                                       heldByTask,
	"GET /v1/orgs/{org}/bots/{bot}/tasks":                            heldByTask,
	"GET /v1/orgs/{org}/bots/{bot}/inbox":                            heldByTask,
	"GET /v1/orgs/{org}/tasks/{task}":                                heldByTask,
	"PATCH /v1/orgs/{org}/tasks/{task}":                              heldByTask,
	"POST /v1/orgs/{org}/tasks":                                      heldByTask,
	"PUT /v1/orgs/{org}/tasks/{task}/readers":                        heldByTask,
	"PUT /v1/orgs/{org}/tasks/{task}/helpers":                        heldByTask,
	"GET /v1/orgs/{org}/tasks/{task}/moves":                          heldByTask,
	"POST /v1/orgs/{org}/tasks/{task}/moves":                         heldByTask,
	"POST /v1/orgs/{org}/tasks/{task}/links":                         heldByTask,
	"DELETE /v1/orgs/{org}/tasks/{task}/links":                       heldByTask,
	"GET /v1/orgs/{org}/tasks/{task}/questions":                      heldByTask,
	"POST /v1/orgs/{org}/tasks/{task}/questions/{question}/answer":   heldByTask,
	"POST /v1/orgs/{org}/tasks/{task}/questions/{question}/withdraw": heldByTask,
	"GET /v1/orgs/{org}/tasks/{task}/comments":                       heldByTask,
	"POST /v1/orgs/{org}/tasks/{task}/comments":                      heldByTask,
	"PATCH /v1/orgs/{org}/tasks/{task}/comments/{comment}":           heldByTask,
	"GET /v1/orgs/{org}/work/waiting":                                heldByTask,
	"GET /v1/orgs/{org}/bots/{bot}/finished-tasks":                   heldByTask,
	"DELETE /v1/orgs/{org}/tasks/{task}":                             heldByTask,
	"DELETE /v1/orgs/{org}/tasks/{task}/comments/{comment}":          heldByTask,
	"GET /v1/orgs/{org}/work/bots":                                   heldByTask,
	"POST /v1/orgs/{org}/bots/{bot}/inbox":                           heldByTask,

	// The policy service decides, and is asked of who asked.
	"GET /v1/orgs/{org}/cowork/pages":                                       heldByPolicy,
	"GET /v1/orgs/{org}/page-tasks":                                         heldByPolicy,
	"POST /v1/orgs/{org}/cowork/pages":                                      heldByPolicy,
	"GET /v1/orgs/{org}/cowork/pages/{page}":                                heldByPolicy,
	"PATCH /v1/orgs/{org}/cowork/pages/{page}":                              heldByPolicy,
	"PATCH /v1/orgs/{org}/cowork/pages/{page}/properties":                   heldByPolicy,
	"PUT /v1/orgs/{org}/cowork/pages/{page}/sheet":                          heldByPolicy,
	"POST /v1/orgs/{org}/cowork/pages/{page}/views/{view}/query":            heldByPolicy,
	"GET /v1/orgs/{org}/cowork/pages/{page}/blocks":                         heldByPolicy,
	"GET /v1/orgs/{org}/cowork/pages/{page}/backlinks":                      heldByPolicy,
	"GET /v1/orgs/{org}/cowork/page-search":                                 heldByPolicy,
	"GET /v1/orgs/{org}/cowork/page-tree":                                   heldByPolicy,
	"GET /v1/orgs/{org}/cowork/templates":                                   heldByPolicy,
	"GET /v1/orgs/{org}/cowork/nodes/{node}/file":                           heldByPolicy,
	"GET /v1/orgs/{org}/cowork/nodes/{node}/comments":                       heldByPolicy,
	"POST /v1/orgs/{org}/cowork/nodes/{node}/comments":                      heldByPolicy,
	"PATCH /v1/orgs/{org}/cowork/nodes/{node}/comments/{comment}":           heldByPolicy,
	"POST /v1/orgs/{org}/cowork/uploads/{upload}/finish":                    heldByPolicy,
	"POST /v1/orgs/{org}/registered-bots/{bot}/cowork/pages/{page}/runs":    heldByPolicy,
	"GET /v1/orgs/{org}/cowork/nodes":                                       heldByPolicy,
	"POST /v1/orgs/{org}/cowork/nodes":                                      heldByPolicy,
	"GET /v1/orgs/{org}/cowork/nodes/{node}":                                heldByPolicy,
	"PATCH /v1/orgs/{org}/cowork/nodes/{node}":                              heldByPolicy,
	"GET /v1/orgs/{org}/cowork/nodes/{node}/backlinks":                      heldByPolicy,
	"GET /v1/orgs/{org}/cowork/search":                                      heldByPolicy,
	"GET /v1/orgs/{org}/cowork/tree":                                        heldByPolicy,
	"POST /v1/orgs/{org}/registered-bots/{bot}/cowork/nodes/{node}/runs":    heldByPolicy,
	"GET /v1/orgs/{org}/cowork/pages/{page}/tasks":                          heldByPolicy,
	"GET /v1/orgs/{org}/cowork/pages/{page}/questions":                      heldByPolicy,
	"GET /v1/orgs/{org}/cowork/pages/{page}/task/moves":                     heldByPolicy,
	"GET /v1/orgs/{org}/products":                                           heldByPolicy,
	"POST /v1/orgs/{org}/cowork/nodes/{node}/live/updates":                  heldByPolicy,
	"POST /v1/orgs/{org}/cowork/pages/{page}/live/updates":                  heldByPolicy,
	"PUT /v1/orgs/{org}/cowork/pages/{page}/versions/{version}/name":        heldByPolicy,
	"POST /v1/orgs/{org}/cowork/tasks":                                      heldByPolicy,
	"POST /v1/orgs/{org}/cowork/pages/{page}/task/moves":                    heldByPolicy,
	"POST /v1/orgs/{org}/cowork/pages/{page}/questions/{question}/answer":   heldByPolicy,
	"POST /v1/orgs/{org}/cowork/pages/{page}/questions/{question}/withdraw": heldByPolicy,
	"GET /v1/orgs/{org}/cowork/nodes/{node}/live":                           heldByPolicy,
	"GET /v1/orgs/{org}/cowork/nodes/{node}/live/stream":                    heldByPolicy,
	"POST /v1/orgs/{org}/cowork/nodes/{node}/live/since":                    heldByPolicy,
	"GET /v1/orgs/{org}/cowork/pages/{page}/task":                           heldByPolicy,
	"GET /v1/orgs/{org}/products/{product}/board":                           heldByPolicy,
	"DELETE /v1/orgs/{org}/product-processes/{process}":                     heldByPolicy,
	"DELETE /v1/orgs/{org}/products/{product}":                              heldByPolicy,
	"GET /v1/orgs/{org}/product-limits":                                     heldByPolicy,
	"GET /v1/orgs/{org}/products/{product}":                                 heldByPolicy,
	"GET /v1/orgs/{org}/products/{product}/image":                           heldByPolicy,
	"GET /v1/orgs/{org}/products/{product}/orders":                          heldByPolicy,
	"PATCH /v1/orgs/{org}/products/{product}":                               heldByPolicy,
	"POST /v1/orgs/{org}/products":                                          heldByPolicy,
	"POST /v1/orgs/{org}/products/{product}/processes":                      heldByPolicy,
	"PUT /v1/orgs/{org}/product-limits":                                     heldByPolicy,
	"PUT /v1/orgs/{org}/product-processes/{process}":                        heldByPolicy,
	"PUT /v1/orgs/{org}/products/{product}/promotion":                       heldByPolicy,
	"PUT /v1/orgs/{org}/products/{product}/publication":                     heldByPolicy,
	"DELETE /v1/orgs/{org}/cowork/nodes/{node}/comments/{comment}":          heldByPolicy,
	"POST /v1/orgs/{org}/cowork/nodes/{node}/bot-read-checks":               heldByPolicy,
	"POST /v1/orgs/{org}/cowork/pages/{page}/edits":                         heldByPolicy,
	"POST /v1/orgs/{org}/cowork/pages/{page}/revert":                        heldByPolicy,
	"POST /v1/orgs/{org}/cowork/pages/{page}/take-back":                     heldByPolicy,
	"GET /v1/orgs/{org}/contacts":                                           heldByPolicy,
	"GET /v1/orgs/{org}/contacts/lookup":                                    heldByPolicy,
	"GET /v1/orgs/{org}/contacts/search":                                    heldByPolicy,

	// These are the bot's own, by a relationship only the bot is in, or answer
	// no run: a run others asked in is given none. One not in the table is read
	// as one of them.
	"GET /v1/orgs/{org}/registered-bots/{bot}/mail":                                       heldByOwner,
	"GET /v1/orgs/{org}/registered-bots/{bot}/chat":                                       heldByOwner,
	"GET /v1/orgs/{org}/registered-bots/{bot}/chat/messages":                              heldByOwner,
	"GET /v1/orgs/{org}/registered-bots/{bot}/cowork/nodes/{node}/room/messages":          heldByOwner,
	"GET /v1/orgs/{org}/registered-bots/{bot}/cowork/notices":                             heldByOwner,
	"GET /v1/orgs/{org}/registered-bots/{bot}/cowork/tasks":                               heldByOwner,
	"GET /v1/orgs/{org}/registered-bots/{bot}/cowork/shared":                              heldByOwner,
	"GET /v1/orgs/{org}/registered-bots/{bot}/cowork/shared/{share}/comments":             heldByOwner,
	"POST /v1/orgs/{org}/registered-bots/{bot}/cowork/shared/{share}/comments":            heldByOwner,
	"PATCH /v1/orgs/{org}/registered-bots/{bot}/cowork/shared/{share}/comments/{comment}": heldByOwner,
	"GET /v1/orgs/{org}/registered-bots/{bot}/cowork/shared/{share}":                      heldByOwner,
	"PATCH /v1/orgs/{org}/registered-bots/{bot}/cowork/shared/{share}":                    heldByOwner,
	"POST /v1/orgs/{org}/product-items":                                                   heldByOwner,
	"PATCH /v1/orgs/{org}/product-items/{item}":                                           heldByOwner,
	"POST /v1/orgs/{org}/product-items/{item}/hand-on":                                    heldByOwner,
	"POST /v1/orgs/{org}/product-items/{item}/finish":                                     heldByOwner,
	"GET /v1/orgs/{org}/seat-mail":                                                        heldByOwner,
	"PUT /v1/orgs/{org}/cowork/tasks/{page}/errand":                                       heldByOwner,
	"DELETE /v1/orgs/{org}/cowork/tasks/{page}/errand":                                    heldByOwner,
	"POST /v1/me/errands/{errand}/ask":                                                    heldByOwner,
	"POST /v1/me/errands/{errand}/hand-back":                                              heldByOwner,
	"POST /v1/me/errands/{errand}/keep":                                                   heldByOwner,
	"DELETE /v1/orgs/{org}/skills/{skill}":                                                heldByPolicy,
	"GET /v1/orgs/{org}/skills":                                                           heldByOwner,
	"GET /v1/orgs/{org}/skills/{skill}":                                                   heldByOwner,
	"GET /v1/orgs/{org}/skills/{skill}/current":                                           heldByOwner,
	"GET /v1/orgs/{org}/skills/{skill}/versions/{version}":                                heldByOwner,
	"PATCH /v1/orgs/{org}/skills/{skill}":                                                 heldByPolicy,
	"POST /v1/orgs/{org}/skills":                                                          heldByOwner,
	"POST /v1/orgs/{org}/skills/public":                                                   heldByPolicy,
	"POST /v1/orgs/{org}/skills/{skill}/versions":                                         heldByPolicy,
	"GET /v1/store/orders":                                                                heldByOwner,
	"GET /v1/store/orders/{order}":                                                        heldByOwner,
	"POST /v1/store/products/{product}/orders":                                            heldByOwner,

	// These give nothing of another's: what was sent, the bot's memory and own
	// state, its own run's calls, and what a connector reaches, which who asked
	// does not bound (ADR-0481 decision 10).
	"GET /v1/orgs/{org}/cowork/memory-pages/{bot}":                                         heldByNothing,
	"POST /v1/orgs/{org}/cowork/memory-pages/{bot}":                                        heldByNothing,
	"GET /v1/orgs/{org}/cowork/memory-pages/{bot}/{page}":                                  heldByNothing,
	"PATCH /v1/orgs/{org}/cowork/memory-pages/{bot}/{page}":                                heldByNothing,
	"GET /v1/orgs/{org}/cowork/memory/{bot}":                                               heldByNothing,
	"POST /v1/orgs/{org}/cowork/memory/{bot}":                                              heldByNothing,
	"GET /v1/orgs/{org}/cowork/memory/{bot}/{node}":                                        heldByNothing,
	"PATCH /v1/orgs/{org}/cowork/memory/{bot}/{node}":                                      heldByNothing,
	"GET /v1/orgs/{org}/bots/{bot}/connection-tools":                                       heldByNothing,
	"POST /v1/orgs/{org}/bots/{bot}/connection-calls":                                      heldByNothing,
	"GET /v1/orgs/{org}/bots/{bot}/connection-calls/{call}":                                heldByNothing,
	"POST /v1/orgs/{org}/registered-bots/{bot}/connections/token":                          heldByNothing,
	"DELETE /v1/orgs/{org}/cowork/memory/{bot}/{node}":                                     heldByNothing,
	"DELETE /v1/orgs/{org}/cowork/uploads/{upload}":                                        heldByNothing,
	"DELETE /v1/orgs/{org}/registered-bots/{bot}/cowork/shared/{share}/comments/{comment}": heldByNothing,
	"DELETE /v1/orgs/{org}/seats/{seat}/mail/{mail}":                                       heldByNothing,
	"GET /v1/orgs/{org}/cowork/uploads/{upload}":                                           heldByNothing,
	"POST /v1/orgs/{org}/bot-cards":                                                        heldByNothing,
	"POST /v1/orgs/{org}/cowork/memory-pages/{bot}/moved":                                  heldByNothing,
	"POST /v1/orgs/{org}/cowork/uploads":                                                   heldByNothing,
	"PUT /v1/orgs/{org}/cowork/uploads/{upload}/parts/{part}":                              heldByNothing,
	"POST /v1/orgs/{org}/groups/{group}/mail":                                              heldByNothing,
	"POST /v1/orgs/{org}/seats/{seat}/mail":                                                heldByNothing,
	"POST /v1/orgs/{org}/registered-bots/{bot}/mail":                                       heldByNothing,
	"POST /v1/orgs/{org}/registered-bots/{bot}/mail/{mail}/reply":                          heldByNothing,
	"POST /v1/orgs/{org}/registered-bots/{bot}/mail/{mail}/taking":                         heldByNothing,
	"POST /v1/orgs/{org}/registered-bots/{bot}/access":                                     heldByNothing,
	"POST /v1/orgs/{org}/registered-bots/{bot}/chat/messages":                              heldByNothing,
	"POST /v1/orgs/{org}/registered-bots/{bot}/chat/read":                                  heldByNothing,
	"POST /v1/orgs/{org}/registered-bots/{bot}/cowork/nodes/{node}/room/messages":          heldByNothing,
	"POST /v1/orgs/{org}/registered-bots/{bot}/cowork/notices/read":                        heldByNothing,
	"PUT /v1/orgs/{org}/registered-bots/{bot}/presence":                                    heldByNothing,
	"GET /v1/orgs/{org}/bot-skills":                                                        heldByNothing,
	"GET /v1/orgs/{org}/bot-skills/{skill}":                                                heldByNothing,
	"GET /v1/orgs/{org}/services":                                                          heldByNothing,
	"POST /v1/orgs/{org}/bots/{bot}/email/sends":                                           heldByPolicy,
	"GET /v1/orgs/{org}/bots/{bot}/email/threads":                                          heldByPolicy,
	"GET /v1/orgs/{org}/bots/{bot}/email/threads/{thread}":                                 heldByPolicy,
	"GET /v1/orgs/{org}/bots/{bot}/email/sends":                                            heldByPolicy,
	"GET /v1/orgs/{org}/bots/{bot}/email/sends/{send}":                                     heldByPolicy,
	"GET /v1/orgs/{org}/bots/{bot}/email/sends/{send}/attachments/{attachment}":            heldByPolicy,
	"GET /v1/orgs/{org}/bots/{bot}/email":                                                  heldByNothing,
	// These answer a turn of one person's own alone, with what is theirs.
	"GET /v1/orgs/{org}/bots/{bot}/automations":                heldByNothing,
	"POST /v1/orgs/{org}/bots/{bot}/automations":               heldByNothing,
	"GET /v1/orgs/{org}/bots/{bot}/automations/{automation}":   heldByNothing,
	"PATCH /v1/orgs/{org}/bots/{bot}/automations/{automation}": heldByNothing,
	// These are of the conversation the run is in, which who asked in it
	// began or asked in.
	"GET /v1/orgs/{org}/bots/{bot}/waits":           heldByNothing,
	"POST /v1/orgs/{org}/bots/{bot}/waits":          heldByNothing,
	"DELETE /v1/orgs/{org}/bots/{bot}/waits/{wait}": heldByNothing,
}
