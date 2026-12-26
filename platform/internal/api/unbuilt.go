package api

import "net/http"

// NotBuilt answers on mux, as a path the listener does not serve, each
// operation openapi.yaml states and this server does not build whose
// path it serves for another method: the mux would answer those 405,
// which a client does not read as "no such operation here".
func NotBuilt(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/orgs/{org}/iam-policies/try", http.NotFound)
}
