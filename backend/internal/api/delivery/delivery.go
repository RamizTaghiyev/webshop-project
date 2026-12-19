// Package delivery serves a buyer's paid files through the download links that
// checkout issues when an order becomes PAID:
//
//	GET /api/downloads/{token}                   what the link gives access to (not counted)
//	GET /api/downloads/{token}/files/{file_id}  the file itself (counts one download)
//
// The token is looked up by its sha256 (download_grants.token_hash). A link
// works while its order is PAID, until it expires and up to max_downloads times.
package delivery

import (
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/auth"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/httpx"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/storage"
)

// downloadDeadline lets large files finish on slow connections (the server's
// normal write timeout is 15 s).
const downloadDeadline = 30 * time.Minute

// maxTokenLen rejects junk before hashing; real tokens are 43 characters.
const maxTokenLen = 128

type Handler struct {
	q     *db.Queries
	store *storage.Local
	// baseURL is the storefront's address for file links (PUBLIC_BASE_URL);
	// empty makes them relative.
	baseURL string
}

func New(q *db.Queries, store *storage.Local, baseURL string) *Handler {
	return &Handler{q: q, store: store, baseURL: strings.TrimRight(baseURL, "/")}
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/downloads/{token}", h.handleGrant)
	mux.HandleFunc("GET /api/downloads/{token}/files/{file_id}", h.handleFile)
}

// Grant is what one download link gives access to.
type Grant struct {
	ProductID     string    `json:"product_id"`
	Name          string    `json:"name"`
	ExpiresAt     time.Time `json:"expires_at"`
	DownloadsLeft int32     `json:"downloads_left"`
	Files         []File    `json:"files"`
}

type File struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
	Size     uint64 `json:"size"`
	URL      string `json:"url"` // {PUBLIC_BASE_URL}/api/downloads/{token}/files/{id}
}

// grant loads and checks the link; on failure it has written the error.
func (h *Handler) grant(w http.ResponseWriter, r *http.Request) (db.GetDownloadByTokenHashRow, string, bool) {
	// Tokens in URLs: keep them out of caches and Referer headers.
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	token := r.PathValue("token")
	if token == "" || len(token) > maxTokenLen {
		httpx.NotFound(w)
		return db.GetDownloadByTokenHashRow{}, "", false
	}
	g, err := h.q.GetDownloadByTokenHash(r.Context(), auth.HashToken(token))
	if err != nil {
		httpx.WriteErr(w, "load download", err) // unknown token → 404
		return g, "", false
	}
	switch {
	case g.OrderStatus != db.OrderPaid:
		httpx.WriteError(w, http.StatusForbidden, "this order is not paid (or was refunded)")
	case !time.Now().Before(g.ExpiresAt):
		httpx.WriteError(w, http.StatusGone, "this download link has expired")
	case g.DownloadCount >= g.MaxDownloads:
		httpx.WriteError(w, http.StatusGone, "this download link has been used up")
	default:
		return g, token, true
	}
	return g, "", false
}

// GET /api/downloads/{token}
func (h *Handler) handleGrant(w http.ResponseWriter, r *http.Request) {
	g, token, ok := h.grant(w, r)
	if !ok {
		return
	}
	files, err := h.q.ListDownloadableFiles(r.Context(), g.ProductID)
	if err != nil {
		httpx.ServerError(w, "list downloadable files", err)
		return
	}
	out := Grant{
		ProductID: g.ProductID, Name: g.ProductName, ExpiresAt: g.ExpiresAt,
		DownloadsLeft: g.MaxDownloads - g.DownloadCount, Files: make([]File, 0, len(files)),
	}
	for _, f := range files {
		out.Files = append(out.Files, File{
			ID: f.ID, Filename: f.OriginalFilename, Size: f.FileSize,
			URL: h.baseURL + "/api/downloads/" + token + "/files/" + f.ID,
		})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// GET /api/downloads/{token}/files/{file_id}
func (h *Handler) handleFile(w http.ResponseWriter, r *http.Request) {
	g, _, ok := h.grant(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	pf, err := h.q.GetProductFile(ctx, r.PathValue("file_id"))
	if err != nil {
		httpx.WriteErr(w, "load file", err)
		return
	}
	// Only the bought product's paid files; anything else looks like it doesn't exist.
	if pf.ProductID != g.ProductID || pf.UploadStatus != db.FileReady || pf.AccessLevel != db.AccessPurchaseRequired {
		httpx.NotFound(w)
		return
	}
	f, err := h.store.Open(pf.StorageKey)
	if err != nil {
		httpx.ServerError(w, "open product file", err)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		httpx.ServerError(w, "stat product file", err)
		return
	}
	// Count the download only once the file is ready to send. Resuming a broken
	// download (a Range that doesn't start at 0) isn't counted again.
	if counts(r) {
		n, err := h.q.UseDownload(ctx, db.UseDownloadParams{ID: g.ID, Now: time.Now().UTC()})
		if err != nil {
			httpx.ServerError(w, "count download", err)
			return
		}
		if n == 0 { // a concurrent download took the last one, or it just expired
			httpx.WriteError(w, http.StatusGone, "this download link has been used up or has expired")
			return
		}
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(downloadDeadline))
	w.Header().Set("Content-Type", pf.MimeType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": pf.OriginalFilename}))
	http.ServeContent(w, r, "", st.ModTime(), f)
}

// counts reports whether a request starts a new download: a GET (not HEAD) with
// no Range header, or a range from the first byte.
func counts(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	rng := strings.TrimSpace(r.Header.Get("Range"))
	return rng == "" || strings.HasPrefix(rng, "bytes=0-")
}
