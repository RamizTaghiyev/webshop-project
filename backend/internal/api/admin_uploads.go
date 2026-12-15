package api

// Uploads: preview images (product_media, served publicly under /api/media/) and
// product files (product_files, the paid downloads; never served publicly).
//
// Uploads are multipart/form-data with a "file" part plus optional text fields.
// The file is streamed to disk (never fully in memory), hashed with sha256 on the
// way, and only then recorded in the database; on any failure the file is removed.

import (
	"bufio"
	"database/sql"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // register decoders for image.DecodeConfig
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/auth"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/storage"
)

const (
	accessAdminOnly        = "ADMIN_ONLY"
	accessPublic           = "PUBLIC"
	accessPurchaseRequired = "PURCHASE_REQUIRED"

	maxTextField   = 4 << 10 // a form text field
	uploadDeadline = 30 * time.Minute
)

// imageTypes are the accepted preview formats, by sniffed content type.
var imageTypes = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

var mediaExtType = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp"}

// mediaKeyRe matches the keys this server creates for previews: media/<product>/<id>.<ext>.
var mediaKeyRe = regexp.MustCompile(`^media/[0-9a-f-]{36}/[0-9a-f-]{36}\.(png|jpg|gif|webp)$`)

var fileExtRe = regexp.MustCompile(`^[a-z0-9]{1,20}$`)

type AdminMedia struct {
	ID               string    `json:"id"`
	URL              *string   `json:"url"`
	StorageKey       string    `json:"storage_key"`
	OriginalFilename string    `json:"original_filename"`
	MimeType         string    `json:"mime_type"`
	FileSize         uint64    `json:"file_size"`
	Width            *int32    `json:"width"`
	Height           *int32    `json:"height"`
	AltText          *string   `json:"alt_text"`
	IsPrimary        bool      `json:"is_primary"`
	SortOrder        int32     `json:"sort_order"`
	CreatedAt        time.Time `json:"created_at"`
}

func adminMedia(m db.ProductMedium) AdminMedia {
	return AdminMedia{
		ID: m.ID, URL: mediaURL(m.StorageKey), StorageKey: m.StorageKey, OriginalFilename: m.OriginalFilename,
		MimeType: m.MimeType, FileSize: m.FileSize, Width: nullInt32(m.Width), Height: nullInt32(m.Height),
		AltText: nullString(m.AltText), IsPrimary: m.IsPrimary, SortOrder: m.SortOrder, CreatedAt: m.CreatedAt,
	}
}

// mediaURL is the public URL of an uploaded preview; nil for keys without a file
// behind them (e.g. the dev seed's "seed/media/..." placeholders).
func mediaURL(key string) *string {
	if !mediaKeyRe.MatchString(key) {
		return nil
	}
	u := "/api/" + key
	return &u
}

type AdminFile struct {
	ID               string    `json:"id"`
	OriginalFilename string    `json:"original_filename"`
	StorageKey       string    `json:"storage_key"`
	FileExtension    string    `json:"file_extension"`
	MimeType         string    `json:"mime_type"`
	FileSize         uint64    `json:"file_size"`
	ChecksumSHA256   *string   `json:"checksum_sha256"`
	AccessLevel      string    `json:"access_level"`
	UploadStatus     string    `json:"upload_status"`
	CreatedAt        time.Time `json:"created_at"`
}

func adminFile(f db.ProductFile) AdminFile {
	return AdminFile{
		ID: f.ID, OriginalFilename: f.OriginalFilename, StorageKey: f.StorageKey, FileExtension: f.FileExtension,
		MimeType: f.MimeType, FileSize: f.FileSize, ChecksumSHA256: nullString(f.ChecksumSha256),
		AccessLevel: f.AccessLevel, UploadStatus: f.UploadStatus, CreatedAt: f.CreatedAt,
	}
}

// upload is a received file, already stored under key.
type upload struct {
	key      string
	filename string
	ext      string // without the dot
	head     []byte
	saved    storage.Saved
	fields   map[string]string
}

// httpError carries a status code out of receiveUpload.
type httpError struct {
	status int
	msg    string
}

func (e httpError) Error() string { return e.msg }

// receiveUpload streams a multipart body: text fields go to fields, the "file"
// part to storage under the key keyFor picks (it sees the filename and the first
// 512 bytes). The caller must remove up.key if it fails later.
func (s *Server) receiveUpload(w http.ResponseWriter, r *http.Request, maxBytes int64,
	keyFor func(filename string, head []byte) (key, ext string, err error)) (*upload, error) {

	// Large uploads outlive the server's 15s read/write timeouts.
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(uploadDeadline))
	_ = rc.SetWriteDeadline(time.Now().Add(uploadDeadline + time.Minute))

	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+1<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, httpError{http.StatusUnsupportedMediaType, "send multipart/form-data with a \"file\" part"}
	}
	up := &upload{fields: map[string]string{}}
	fail := func(e error) (*upload, error) {
		if up.key != "" {
			s.removeStored(up.key)
		}
		return nil, e
	}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fail(uploadReadError(err))
		}
		name := part.FormName()
		if name != "file" {
			b, err := io.ReadAll(io.LimitReader(part, maxTextField+1))
			if err != nil {
				return fail(uploadReadError(err))
			}
			if len(b) > maxTextField {
				return fail(httpError{http.StatusBadRequest, "form field " + name + " is too long"})
			}
			up.fields[name] = string(b)
			continue
		}
		if up.key != "" {
			return fail(httpError{http.StatusBadRequest, "send exactly one \"file\" part"})
		}
		up.filename = cleanFilename(part.FileName())
		br := bufio.NewReaderSize(part, 4096)
		head, _ := br.Peek(512)
		key, ext, err := keyFor(up.filename, head)
		if err != nil {
			return fail(err)
		}
		saved, err := s.store.Save(key, br, maxBytes)
		switch {
		case errors.Is(err, storage.ErrTooLarge):
			return fail(httpError{http.StatusRequestEntityTooLarge, fmt.Sprintf("file is larger than %d MB", maxBytes>>20)})
		case errors.Is(err, storage.ErrEmpty):
			return fail(httpError{http.StatusBadRequest, "file is empty"})
		case err != nil:
			return fail(uploadReadError(err))
		}
		up.key, up.ext, up.saved, up.head = key, ext, saved, saved.Head
	}
	if up.key == "" {
		return nil, httpError{http.StatusBadRequest, "missing the \"file\" part"}
	}
	return up, nil
}

func uploadReadError(err error) error {
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		return httpError{http.StatusRequestEntityTooLarge, "upload too large"}
	}
	return httpError{http.StatusBadRequest, "could not read the upload: " + err.Error()}
}

// cleanFilename keeps the base name only, at most 255 characters.
func cleanFilename(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, `\`, "/"))
	if name == "." || name == "/" || name == "" {
		name = "upload"
	}
	if r := []rune(name); len(r) > 255 {
		name = string(r[len(r)-255:])
	}
	return name
}

func writeUploadError(w http.ResponseWriter, what string, err error) {
	var he httpError
	if errors.As(err, &he) {
		writeError(w, he.status, he.msg)
		return
	}
	writeDBError(w, what, err)
}

// ---------- media ----------

// POST /api/admin/products/{id}/media: multipart "file" (PNG, JPEG, GIF or WebP),
// optional "alt_text", "is_primary" (true/false), "sort_order". The first image
// of a product becomes primary automatically.
func (s *Server) handleUploadMedia(w http.ResponseWriter, r *http.Request) {
	productID := r.PathValue("id")
	if _, err := s.q.AdminGetProduct(r.Context(), productID); err != nil {
		writeDBError(w, "upload media", err)
		return
	}
	mediaID := auth.NewID()
	up, err := s.receiveUpload(w, r, s.limit.MaxImageBytes, func(_ string, head []byte) (string, string, error) {
		ext, ok := imageTypes[http.DetectContentType(head)]
		if !ok {
			return "", "", httpError{http.StatusUnsupportedMediaType, "image must be PNG, JPEG, GIF or WebP"}
		}
		return "media/" + productID + "/" + mediaID + ext, strings.TrimPrefix(ext, "."), nil
	})
	if err != nil {
		writeUploadError(w, "upload media", err)
		return
	}

	m := db.CreateMediaParams{
		ID: mediaID, ProductID: productID, OriginalFilename: up.filename, StorageKey: up.key,
		MimeType: mediaExtType["."+up.ext], FileSize: uint64(up.saved.Size),
	}
	err = func() error {
		if alt := strings.TrimSpace(up.fields["alt_text"]); alt != "" {
			if len([]rune(alt)) > 255 {
				return invalid("alt_text must be at most 255 characters")
			}
			m.AltText.String, m.AltText.Valid = alt, true
		}
		if v := up.fields["sort_order"]; v != "" {
			n, err := strconv.ParseInt(v, 10, 32)
			if err != nil || n < 0 {
				return invalid("sort_order must be 0 or more")
			}
			m.SortOrder = int32(n)
		}
		wantPrimary, _ := strconv.ParseBool(up.fields["is_primary"])
		if f, err := s.store.Open(up.key); err == nil {
			if cfg, _, err := image.DecodeConfig(f); err == nil && cfg.Width > 0 && cfg.Height > 0 {
				m.Width.Int32, m.Width.Valid = int32(cfg.Width), true
				m.Height.Int32, m.Height.Valid = int32(cfg.Height), true
			}
			f.Close()
		}
		return s.inTx(r.Context(), func(q *db.Queries) error {
			ctx := r.Context()
			if _, err := q.GetProductForUpdate(ctx, productID); err != nil {
				return err
			}
			n, err := q.CountProductMedia(ctx, productID)
			if err != nil {
				return err
			}
			m.IsPrimary = wantPrimary || n == 0
			if m.IsPrimary {
				if err := q.ClearPrimaryMedia(ctx, productID); err != nil {
					return err
				}
			}
			if err := q.CreateMedia(ctx, m); err != nil {
				return err
			}
			return s.auditTx(r, q, "media.create", "product", productID,
				map[string]any{"media_id": mediaID, "filename": up.filename, "size": up.saved.Size})
		})
	}()
	if err != nil {
		s.removeStored(up.key)
		writeDBError(w, "upload media", err)
		return
	}
	s.writeMedia(w, r, http.StatusCreated, mediaID)
}

type mediaInput struct {
	AltText   opt[string] `json:"alt_text"`
	IsPrimary opt[bool]   `json:"is_primary"`
	SortOrder opt[int32]  `json:"sort_order"`
}

// PATCH /api/admin/media/{id}: alt_text, sort_order, or is_primary: true to make
// it the product's main image.
func (s *Server) handleUpdateMedia(w http.ResponseWriter, r *http.Request) {
	var in mediaInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.IsPrimary.Set && !in.IsPrimary.V {
		badRequest(w, "to change the primary image, set is_primary: true on the new one")
		return
	}
	id := r.PathValue("id")
	err := s.inTx(r.Context(), func(q *db.Queries) error {
		ctx := r.Context()
		m, err := q.GetMedia(ctx, id)
		if err != nil {
			return err
		}
		if _, err := q.GetProductForUpdate(ctx, m.ProductID); err != nil {
			return err
		}
		if m.AltText, err = optionalText("alt_text", in.AltText, m.AltText, 255); err != nil {
			return err
		}
		if in.SortOrder.Set && !in.SortOrder.Null {
			if in.SortOrder.V < 0 {
				return invalid("sort_order must be 0 or more")
			}
			m.SortOrder = in.SortOrder.V
		}
		if in.IsPrimary.Set && !m.IsPrimary {
			if err := q.ClearPrimaryMedia(ctx, m.ProductID); err != nil {
				return err
			}
			m.IsPrimary = true
		}
		if err := q.UpdateMedia(ctx, db.UpdateMediaParams{AltText: m.AltText, IsPrimary: m.IsPrimary, SortOrder: m.SortOrder, ID: id}); err != nil {
			return err
		}
		return s.auditTx(r, q, "media.update", "product", m.ProductID, map[string]any{"media_id": id,
			"fields": setFields(map[string]bool{"alt_text": in.AltText.Set, "is_primary": in.IsPrimary.Set, "sort_order": in.SortOrder.Set})})
	})
	if err != nil {
		writeDBError(w, "update media", err)
		return
	}
	s.writeMedia(w, r, http.StatusOK, id)
}

// DELETE /api/admin/media/{id}. If it was the primary image, the next one takes over.
func (s *Server) handleDeleteMedia(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var key string
	err := s.inTx(r.Context(), func(q *db.Queries) error {
		ctx := r.Context()
		m, err := q.GetMedia(ctx, id)
		if err != nil {
			return err
		}
		if _, err := q.GetProductForUpdate(ctx, m.ProductID); err != nil {
			return err
		}
		if err := q.DeleteMedia(ctx, id); err != nil {
			return err
		}
		if m.IsPrimary {
			if err := q.PromoteFirstMedia(ctx, m.ProductID); err != nil {
				return err
			}
		}
		key = m.StorageKey
		return s.auditTx(r, q, "media.delete", "product", m.ProductID, map[string]any{"media_id": id, "filename": m.OriginalFilename})
	})
	if err != nil {
		writeDBError(w, "delete media", err)
		return
	}
	s.removeStored(key)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) writeMedia(w http.ResponseWriter, r *http.Request, status int, id string) {
	m, err := s.q.GetMedia(r.Context(), id)
	if err != nil {
		writeDBError(w, "load media", err)
		return
	}
	writeJSON(w, status, adminMedia(m))
}

// GET /api/media/{path...}: public preview images uploaded through the admin API.
func (s *Server) handleServeMedia(w http.ResponseWriter, r *http.Request) {
	key := "media/" + r.PathValue("path")
	if !mediaKeyRe.MatchString(key) {
		notFound(w)
		return
	}
	f, err := s.store.Open(key)
	if err != nil {
		notFound(w)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		serverError(w, "stat media", err)
		return
	}
	w.Header().Set("Content-Type", mediaExtType[path.Ext(key)])
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Keys are never reused (a new upload gets a new id), so caching is safe.
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeContent(w, r, "", st.ModTime(), f)
}

// ---------- product files ----------

// POST /api/admin/products/{id}/files: multipart "file" plus optional
// "access_level" (PURCHASE_REQUIRED by default, PUBLIC or ADMIN_ONLY).
func (s *Server) handleUploadFile(w http.ResponseWriter, r *http.Request) {
	productID := r.PathValue("id")
	if _, err := s.q.AdminGetProduct(r.Context(), productID); err != nil {
		writeDBError(w, "upload file", err)
		return
	}
	fileID := auth.NewID()
	up, err := s.receiveUpload(w, r, s.limit.MaxFileBytes, func(filename string, _ []byte) (string, string, error) {
		ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(filename)), ".")
		if !fileExtRe.MatchString(ext) {
			ext = "bin"
		}
		return "files/" + productID + "/" + fileID + "." + ext, ext, nil
	})
	if err != nil {
		writeUploadError(w, "upload file", err)
		return
	}

	access := strings.ToUpper(strings.TrimSpace(up.fields["access_level"]))
	if access == "" {
		access = accessPurchaseRequired
	}
	err = func() error {
		if !validAccess(access) {
			return invalid("access_level must be PURCHASE_REQUIRED, PUBLIC or ADMIN_ONLY")
		}
		return s.inTx(r.Context(), func(q *db.Queries) error {
			ctx := r.Context()
			if _, err := q.GetProductForUpdate(ctx, productID); err != nil {
				return err
			}
			if err := q.CreateProductFile(ctx, db.CreateProductFileParams{
				ID: fileID, ProductID: productID, OriginalFilename: up.filename, StorageKey: up.key,
				FileExtension: up.ext, MimeType: fileMimeType(up.ext, up.head), FileSize: uint64(up.saved.Size),
				ChecksumSha256: sql.NullString{String: up.saved.SHA256, Valid: true}, AccessLevel: access,
			}); err != nil {
				return err
			}
			return s.auditTx(r, q, "file.create", "product", productID, map[string]any{
				"file_id": fileID, "filename": up.filename, "size": up.saved.Size, "sha256": up.saved.SHA256, "access_level": access})
		})
	}()
	if err != nil {
		s.removeStored(up.key)
		writeDBError(w, "upload file", err)
		return
	}
	s.writeFile(w, r, http.StatusCreated, fileID)
}

func validAccess(a string) bool {
	return a == accessPurchaseRequired || a == accessPublic || a == accessAdminOnly
}

// fileMimeType prefers the extension's type, then content sniffing.
func fileMimeType(ext string, head []byte) string {
	t := mime.TypeByExtension("." + ext)
	if t == "" {
		t = http.DetectContentType(head)
	}
	if base, _, err := mime.ParseMediaType(t); err == nil {
		t = base
	}
	if len(t) > 100 {
		t = "application/octet-stream"
	}
	return t
}

type fileInput struct {
	AccessLevel string `json:"access_level"`
}

// PATCH /api/admin/files/{id} {"access_level": ...}
func (s *Server) handleUpdateFile(w http.ResponseWriter, r *http.Request) {
	var in fileInput
	if !decodeJSON(w, r, &in) {
		return
	}
	in.AccessLevel = strings.ToUpper(in.AccessLevel)
	if !validAccess(in.AccessLevel) {
		badRequest(w, "access_level must be PURCHASE_REQUIRED, PUBLIC or ADMIN_ONLY")
		return
	}
	id := r.PathValue("id")
	err := s.inTx(r.Context(), func(q *db.Queries) error {
		ctx := r.Context()
		f, err := q.GetProductFile(ctx, id)
		if err != nil {
			return err
		}
		if f.AccessLevel == accessPurchaseRequired && in.AccessLevel != accessPurchaseRequired {
			if err := s.keepOneDownload(r, q, f.ProductID); err != nil {
				return err
			}
		}
		if err := q.UpdateProductFileAccess(ctx, db.UpdateProductFileAccessParams{AccessLevel: in.AccessLevel, ID: id}); err != nil {
			return err
		}
		return s.auditTx(r, q, "file.update", "product", f.ProductID,
			map[string]any{"file_id": id, "from": f.AccessLevel, "to": in.AccessLevel})
	})
	if err != nil {
		writeDBError(w, "update file", err)
		return
	}
	s.writeFile(w, r, http.StatusOK, id)
}

// DELETE /api/admin/files/{id}
func (s *Server) handleDeleteFile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var key string
	err := s.inTx(r.Context(), func(q *db.Queries) error {
		ctx := r.Context()
		f, err := q.GetProductFile(ctx, id)
		if err != nil {
			return err
		}
		if f.AccessLevel == accessPurchaseRequired && f.UploadStatus == "READY" {
			if err := s.keepOneDownload(r, q, f.ProductID); err != nil {
				return err
			}
		}
		if err := q.DeleteProductFile(ctx, id); err != nil {
			return err
		}
		key = f.StorageKey
		return s.auditTx(r, q, "file.delete", "product", f.ProductID, map[string]any{"file_id": id, "filename": f.OriginalFilename})
	})
	if err != nil {
		writeDBError(w, "delete file", err)
		return
	}
	s.removeStored(key)
	w.WriteHeader(http.StatusNoContent)
}

// keepOneDownload refuses to take away the last purchasable file of a published
// product (locks the product row first).
func (s *Server) keepOneDownload(r *http.Request, q *db.Queries, productID string) error {
	p, err := q.GetProductForUpdate(r.Context(), productID)
	if err != nil {
		return err
	}
	if p.Status != statusPublished {
		return nil
	}
	n, err := q.CountReadyPurchaseFiles(r.Context(), productID)
	if err != nil {
		return err
	}
	if n <= 1 {
		return conflictError{"this is the last downloadable file of a published product; unpublish it first or upload another"}
	}
	return nil
}

// GET /api/admin/files/{id}/download: admins can fetch any product file.
func (s *Server) handleDownloadFile(w http.ResponseWriter, r *http.Request) {
	pf, err := s.q.GetProductFile(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDBError(w, "download file", err)
		return
	}
	f, err := s.store.Open(pf.StorageKey)
	if err != nil {
		serverError(w, "open product file", err)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		serverError(w, "stat product file", err)
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(uploadDeadline))
	w.Header().Set("Content-Type", pf.MimeType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": pf.OriginalFilename}))
	http.ServeContent(w, r, "", st.ModTime(), f)
}

func (s *Server) writeFile(w http.ResponseWriter, r *http.Request, status int, id string) {
	f, err := s.q.GetProductFile(r.Context(), id)
	if err != nil {
		writeDBError(w, "load file", err)
		return
	}
	writeJSON(w, status, adminFile(f))
}
