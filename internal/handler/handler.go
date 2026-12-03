package handler

import (
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"slices"
	"strings"

	"github.com/zxpbenson/fsrv/internal/service"
	"github.com/zxpbenson/fsrv/internal/util"
)

// PageParam holds parameters for HTML templates
type PageParam struct {
	Title   string
	Msgs    []string
	Param1  string
	Param2  string
	Param3  string
	Param4  string
	Param5  string
	Files   []service.File
	Empty   bool
	DelAble bool
	// Ns is the canonical namespace the page was rendered for, so links and
	// forms in the template stay inside it instead of falling back to default.
	Ns string
	// Namespaces lists every namespace the page may switch to, default first.
	Namespaces []string
}

// Handler handles HTTP requests
type Handler struct {
	svc       *service.Service
	templates *template.Template
}

// New creates a new HTTP handler
func New(svc *service.Service, templateFS fs.FS) (*Handler, error) {
	templates, err := template.ParseFS(templateFS, "*.html")
	if err != nil {
		return nil, fmt.Errorf("failed to parse templates: %w", err)
	}

	return &Handler{
		svc:       svc,
		templates: templates,
	}, nil
}

// quoteName escapes name for use inside a quoted-string. Quotes and backslashes
// are escaped and control characters become '_'; everything else, including
// multi-byte UTF-8, is passed through untouched.
func quoteName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r < 0x20 || r == 0x7f:
			b.WriteByte('_')
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "download"
	}
	return b.String()
}

// contentDisposition builds the attachment header for name.
//
// The plain filename parameter always carries the real name, UTF-8 bytes and
// all, because that is the only parameter curl's -OJ (--remote-header-name)
// reads — curl 8.4.0 ignores filename* entirely and falls back to the last URL
// segment without it, which here would be "download". For names that are not
// plain ASCII an RFC 5987 filename* is appended as well so conforming clients
// get an unambiguous encoding. ASCII names produce exactly the old header.
func contentDisposition(name string) string {
	v := `attachment; filename="` + quoteName(name) + `"`

	plain := true
	for _, r := range name {
		if r < 0x20 || r > 0x7e {
			plain = false
			break
		}
	}
	if plain {
		return v
	}

	// mime.FormatMediaType yields "attachment; filename*=utf-8''..."; reuse its
	// percent-encoding and keep only the parameter part.
	encoded := mime.FormatMediaType("attachment", map[string]string{"filename": name})
	if i := strings.Index(encoded, "; "); i >= 0 {
		v += encoded[i:]
	}
	return v
}

// renderTemplate renders an HTML template with the given parameters
func (h *Handler) renderTemplate(w http.ResponseWriter, name string, param *PageParam) {
	if err := h.templates.ExecuteTemplate(w, name, param); err != nil {
		log.Printf("Error executing template %s: %v", name, err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
	}
}

// renderInfo renders an info page with the given HTTP status code and messages
func (h *Handler) renderInfo(w http.ResponseWriter, statusCode int, msgs ...string) {
	h.renderInfoNs(w, statusCode, "", msgs...)
}

// renderInfoNs is renderInfo for a request that belongs to a namespace, so the
// page's navigation stays inside it.
func (h *Handler) renderInfoNs(w http.ResponseWriter, statusCode int, ns string, msgs ...string) {
	w.WriteHeader(statusCode)
	param := &PageParam{
		Title: "FSrv Info",
		Msgs:  msgs,
		Ns:    ns,
	}
	h.renderTemplate(w, "info.html", param)
}

// requestNs returns the canonical namespace for the request. An absent or blank
// ns parameter selects the default namespace, which is why a client that has
// never heard of namespaces keeps working unchanged.
func requestNs(r *http.Request) (string, error) {
	ns, err := util.SafeNamespace(r.URL.Query().Get("ns"))
	if err != nil {
		return "", &service.ServiceError{Msg: err.Error(), Sentinel: service.ErrInvalidPath}
	}
	return ns, nil
}

// checkMethod checks if the request method matches the expected method
func (h *Handler) checkMethod(w http.ResponseWriter, r *http.Request, method string) bool {
	if r.Method != method {
		w.Header().Set("Allow", method)
		h.renderInfo(w, http.StatusMethodNotAllowed, fmt.Sprintf("HTTP Method should be '%s'", method))
		return false
	}
	return true
}

// statusFromError returns the appropriate HTTP status code for a service error.
func statusFromError(err error) int {
	switch {
	case errors.Is(err, service.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, service.ErrConflict):
		return http.StatusConflict
	case errors.Is(err, service.ErrInvalidPath):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

// UploadPage renders the upload page
func (h *Handler) UploadPage(w http.ResponseWriter, r *http.Request) {
	if !h.checkMethod(w, r, "GET") {
		return
	}

	ns, err := requestNs(r)
	if err != nil {
		h.renderInfo(w, statusFromError(err), err.Error())
		return
	}

	namespaces, err := h.svc.ListNamespaces()
	if err != nil {
		h.renderInfoNs(w, statusFromError(err), ns, fmt.Sprintf("Failed to list namespaces: %v", err))
		return
	}

	hostname, port, maxSize := h.svc.GetServerInfo()
	param := &PageParam{
		Title:      "FSrv Upload",
		Param1:     hostname,
		Param2:     port,
		Param3:     maxSize,
		Ns:         ns,
		Namespaces: namespaces,
	}
	h.renderTemplate(w, "upload.html", param)
}

// uploadNs resolves the namespace for an upload. An explicit ns query parameter
// takes precedence so existing ?ns= URLs and curl commands keep working;
// otherwise the ns field submitted by the upload page is used. The multipart
// form must already be parsed, which r.FormFile does.
func uploadNs(r *http.Request) (string, error) {
	raw := r.URL.Query().Get("ns")
	if strings.TrimSpace(raw) == "" {
		raw = r.FormValue("ns")
	}

	ns, err := util.SafeNamespace(raw)
	if err != nil {
		return "", &service.ServiceError{Msg: err.Error(), Sentinel: service.ErrInvalidPath}
	}
	return ns, nil
}

// UploadFile handles file upload
func (h *Handler) UploadFile(w http.ResponseWriter, r *http.Request) {
	if !h.checkMethod(w, r, "POST") {
		return
	}

	// Limit file size. This must happen before the body is parsed, since the
	// namespace may arrive as a form field alongside the file.
	r.Body = http.MaxBytesReader(w, r.Body, h.svc.GetMaxUploadSize())

	file, header, err := r.FormFile("file")
	if err != nil {
		// Best effort for the error page: the namespace may only be known from
		// the query string at this point.
		ns, _ := requestNs(r)

		status := http.StatusBadRequest
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			status = http.StatusRequestEntityTooLarge
		}
		h.renderInfoNs(w, status, ns, "No file selected for upload or file is too large")
		log.Printf("Failed to upload file: %v", err)
		return
	}
	defer file.Close()

	ns, err := uploadNs(r)
	if err != nil {
		h.renderInfo(w, statusFromError(err), err.Error())
		return
	}

	size, err := h.svc.UploadFile(ns, header.Filename, file)
	if err != nil {
		h.renderInfoNs(w, statusFromError(err), ns, "File upload failed!", err.Error())
		log.Printf("Failed to upload file: %v", err)
		return
	}

	humanSize := util.HumanReadableSize(size)
	currentTime := service.GetCurrentTime()
	h.renderInfoNs(w, http.StatusOK, ns,
		"Uploaded file successfully!",
		fmt.Sprintf("Namespace: %s", ns),
		fmt.Sprintf("Uploaded file: %s", header.Filename),
		fmt.Sprintf("Size: %s", humanSize),
		fmt.Sprintf("Time: %s", currentTime))
}

// ListFiles renders the file list page
func (h *Handler) ListFiles(w http.ResponseWriter, r *http.Request) {
	if !h.checkMethod(w, r, "GET") {
		return
	}

	ns, err := requestNs(r)
	if err != nil {
		h.renderInfo(w, statusFromError(err), err.Error())
		return
	}

	namespaces, err := h.svc.ListNamespaces()
	if err != nil {
		h.renderInfoNs(w, statusFromError(err), ns, fmt.Sprintf("Failed to list namespaces: %v", err))
		return
	}

	// Without an explicit ns the page opens the first namespace in name order.
	// This applies to the listing page only; every other endpoint still treats
	// a missing ns as the default namespace.
	if strings.TrimSpace(r.URL.Query().Get("ns")) == "" && len(namespaces) > 0 {
		ns = namespaces[0]
	}

	// A namespace that has never received an upload has no directory yet. Show
	// it anyway so the selector always reflects the namespace being viewed.
	if !slices.Contains(namespaces, ns) {
		namespaces = append(namespaces, ns)
		slices.Sort(namespaces)
	}

	files, err := h.svc.ListFiles(ns)
	if err != nil {
		h.renderInfoNs(w, statusFromError(err), ns, fmt.Sprintf("Failed to list files: %v", err))
		return
	}

	param := &PageParam{
		Title:      "FSrv Files",
		Files:      files,
		Empty:      len(files) == 0,
		DelAble:    h.svc.IsDeleteEnabled(),
		Ns:         ns,
		Namespaces: namespaces,
	}
	h.renderTemplate(w, "files.html", param)
}

// DeleteFile handles file deletion
func (h *Handler) DeleteFile(w http.ResponseWriter, r *http.Request) {
	if !h.checkMethod(w, r, "DELETE") {
		return
	}

	// -d is the master switch for deletion; enforce it at the API level too,
	// not merely by hiding the button in the UI.
	if !h.svc.IsDeleteEnabled() {
		h.renderInfo(w, http.StatusForbidden, "Delete is disabled. Start the server with -d to enable it.")
		return
	}

	ns, err := requestNs(r)
	if err != nil {
		h.renderInfo(w, statusFromError(err), err.Error())
		return
	}

	filename := util.SafeFileName(r.URL.Query().Get("file"))
	if err := h.svc.DeleteFile(ns, filename); err != nil {
		h.renderInfoNs(w, statusFromError(err), ns, err.Error())
		return
	}

	log.Printf("Deleted file successfully: %s/%s", ns, filename)
	h.renderInfoNs(w, http.StatusOK, ns, fmt.Sprintf("Deleted file successfully: '%s' (namespace: %s)", filename, ns))
}

// DownloadFile handles file download
func (h *Handler) DownloadFile(w http.ResponseWriter, r *http.Request) {
	if !h.checkMethod(w, r, "GET") {
		return
	}

	ns, err := requestNs(r)
	if err != nil {
		h.renderInfo(w, statusFromError(err), err.Error())
		return
	}

	filename := util.SafeFileName(r.URL.Query().Get("file"))

	// Open file safely using service
	file, err := h.svc.OpenFile(ns, filename)
	if err != nil {
		h.renderInfoNs(w, statusFromError(err), ns, err.Error())
		return
	}
	defer file.Close()

	// Get file info for ServeContent
	fileInfo, err := file.Stat()
	if err != nil {
		h.renderInfoNs(w, http.StatusInternalServerError, ns, "Failed to get file info: "+err.Error())
		return
	}

	// Set response headers for file download. The advertised name is derived
	// from the sanitised name so it always matches the file actually served.
	w.Header().Set("Content-Disposition", contentDisposition(filename))
	w.Header().Set("Content-Type", "application/octet-stream")

	// Serve the file content
	// Note: We use ServeContent instead of ServeFile because we already hold the open file handle.
	// This ensures that we are serving the exact file we opened under the protection of the service lock.
	http.ServeContent(w, r, filename, fileInfo.ModTime(), file)

	log.Printf("Downloaded file successfully: %s", filename)
}

// RegisterRoutes registers all HTTP routes
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/toUpload", h.UploadPage)
	mux.HandleFunc("/upload", h.UploadFile)
	mux.HandleFunc("/files", h.ListFiles)
	mux.HandleFunc("/download", h.DownloadFile)
	mux.HandleFunc("/del", h.DeleteFile)
	mux.HandleFunc("/", h.ListFiles)
}
