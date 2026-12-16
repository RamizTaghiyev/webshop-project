// Package httpx holds the HTTP plumbing shared by every API package: JSON
// responses and request bodies, error mapping, paging and request logging.
package httpx

import (
	"encoding/json"
	"log"
	"net/http"
)

// errorBody is the body of every non-2xx response: {"error": "..."}.
type errorBody struct {
	Error string `json:"error"`
}

// WriteJSON writes v as the JSON response body with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write json: %v", err)
	}
}

// WriteError writes {"error": msg} with the given status.
func WriteError(w http.ResponseWriter, status int, msg string) {
	WriteJSON(w, status, errorBody{Error: msg})
}

func BadRequest(w http.ResponseWriter, msg string) { WriteError(w, http.StatusBadRequest, msg) }

func NotFound(w http.ResponseWriter) { WriteError(w, http.StatusNotFound, "not found") }

// ServerError logs the real cause and returns a generic message to the client.
func ServerError(w http.ResponseWriter, what string, err error) {
	log.Printf("%s: %v", what, err)
	WriteError(w, http.StatusInternalServerError, "internal server error")
}
