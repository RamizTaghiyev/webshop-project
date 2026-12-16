package catalog

import (
	"net/http"
	"path"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/httpx"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/storage"
)

// mediaTypes maps a preview image's extension to its content type.
var mediaTypes = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp"}

// GET /api/media/{path...}: public preview images uploaded through the admin API.
func (h *Handler) handleServeMedia(w http.ResponseWriter, r *http.Request) {
	key := "media/" + r.PathValue("path")
	if !storage.IsMediaKey(key) {
		httpx.NotFound(w)
		return
	}
	f, err := h.store.Open(key)
	if err != nil {
		httpx.NotFound(w)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		httpx.ServerError(w, "stat media", err)
		return
	}
	w.Header().Set("Content-Type", mediaTypes[path.Ext(key)])
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Keys are never reused (a new upload gets a new id), so caching is safe.
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeContent(w, r, "", st.ModTime(), f)
}
