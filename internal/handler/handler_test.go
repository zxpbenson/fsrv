package handler

import (
	"bytes"
	"html"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zxpbenson/fsrv/internal/config"
	"github.com/zxpbenson/fsrv/internal/service"
	"github.com/zxpbenson/fsrv/internal/util"
)

// nsDir returns the directory of a namespace inside a test store, creating it
// so a test can place files there directly instead of going through upload.
func nsDir(t testing.TB, store, ns string) string {
	dir := filepath.Join(store, ns)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("Failed to create namespace dir: %v", err)
	}
	return dir
}

func setupTestHandler(t testing.TB) (*Handler, string) {
	return setupTestHandlerWithDelete(t, true)
}

func setupTestHandlerWithDelete(t testing.TB, delAble bool) (*Handler, string) {
	// Create temporary directory for testing
	tmpDir, err := os.MkdirTemp("", "fsrv-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}

	// Create temporary templates directory
	templateDir := filepath.Join(tmpDir, "templates")
	if err := os.MkdirAll(templateDir, 0755); err != nil {
		t.Fatalf("Failed to create templates dir: %v", err)
	}

	// Create test templates. info.html renders Ns so tests can assert that a
	// response stays inside the namespace it was requested for.
	templates := map[string]string{
		"files.html":  `{{.Title}}|ns={{.Ns}}|list={{range .Namespaces}}{{.}},{{end}}`,
		"info.html":   `{{.Title}}|ns={{.Ns}}{{range .Msgs}}{{.}}{{end}}`,
		"upload.html": `{{.Title}}|ns={{.Ns}}|list={{range .Namespaces}}{{.}},{{end}}`,
	}

	for name, content := range templates {
		if err := os.WriteFile(filepath.Join(templateDir, name), []byte(content), 0644); err != nil {
			t.Fatalf("Failed to create template %s: %v", name, err)
		}
	}

	cfg := &config.Config{
		Port:     "8080",
		DelAble:  delAble,
		Hostname: "localhost",
		Store:    tmpDir,
		Max:      32,
	}

	svc := service.New(cfg)
	h, err := New(svc, os.DirFS(templateDir))
	if err != nil {
		t.Fatalf("Failed to create handler: %v", err)
	}

	return h, tmpDir
}

func cleanupTestHandler(t testing.TB, tmpDir string) {
	if err := os.RemoveAll(tmpDir); err != nil {
		t.Logf("Failed to cleanup temp dir: %v", err)
	}
}

func TestNew(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "fsrv-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	// Create templates directory
	templateDir := filepath.Join(tmpDir, "templates")
	if err := os.MkdirAll(templateDir, 0755); err != nil {
		t.Fatalf("Failed to create templates dir: %v", err)
	}

	// Create test template
	if err := os.WriteFile(filepath.Join(templateDir, "files.html"), []byte("test"), 0644); err != nil {
		t.Fatalf("Failed to create template: %v", err)
	}

	cfg := &config.Config{
		Port:     "8080",
		DelAble:  true,
		Hostname: "localhost",
		Store:    tmpDir,
		Max:      32,
	}

	svc := service.New(cfg)
	h, err := New(svc, os.DirFS(templateDir))
	if err != nil {
		t.Errorf("New() error = %v", err)
		return
	}

	if h == nil {
		t.Error("New() returned nil")
	}

	if h.svc != svc {
		t.Error("New() did not set service correctly")
	}

	if h.templates == nil {
		t.Error("New() did not set templates")
	}
}

func TestHandler_UploadPage(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	req := httptest.NewRequest("GET", "/toUpload", nil)
	w := httptest.NewRecorder()

	h.UploadPage(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("UploadPage() status = %d, want %d", w.Code, http.StatusOK)
	}

	body := w.Body.String()
	if !strings.Contains(body, "FSrv Upload") {
		t.Error("UploadPage() response does not contain expected title")
	}
}

func TestHandler_UploadPage_WrongMethod(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	req := httptest.NewRequest("POST", "/toUpload", nil)
	w := httptest.NewRecorder()

	h.UploadPage(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("UploadPage() status = %d, want %d", w.Code, http.StatusMethodNotAllowed)
	}

	body := html.UnescapeString(w.Body.String())
	if !strings.Contains(body, "HTTP Method should be 'GET'") {
		t.Errorf("UploadPage() response does not contain error message. Body: %q", body)
	}
}

func TestHandler_UploadFile(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	// Create multipart form
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreateFormFile("file", "test.txt")
	if err != nil {
		t.Fatalf("Failed to create form file: %v", err)
	}
	part.Write([]byte("test content"))
	writer.Close()

	req := httptest.NewRequest("POST", "/upload", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	w := httptest.NewRecorder()

	h.UploadFile(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("UploadFile() status = %d, want %d", w.Code, http.StatusOK)
	}

	bodyStr := w.Body.String()
	if !strings.Contains(bodyStr, "Uploaded file successfully") {
		t.Error("UploadFile() response does not contain success message")
	}

	// Verify file was created
	filePath := filepath.Join(nsDir(t, tmpDir, util.DefaultNamespace), "test.txt")
	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		t.Error("Uploaded file does not exist")
	}
}

func TestHandler_UploadFile_NoFile(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	req := httptest.NewRequest("POST", "/upload", nil)
	w := httptest.NewRecorder()

	h.UploadFile(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("UploadFile() status = %d, want %d", w.Code, http.StatusBadRequest)
	}

	body := w.Body.String()
	if !strings.Contains(body, "No file selected") {
		t.Error("UploadFile() response does not contain error message")
	}
}

func TestHandler_UploadFile_WrongMethod(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	req := httptest.NewRequest("GET", "/upload", nil)
	w := httptest.NewRecorder()

	h.UploadFile(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("UploadFile() status = %d, want %d", w.Code, http.StatusMethodNotAllowed)
	}

	body := html.UnescapeString(w.Body.String())
	if !strings.Contains(body, "HTTP Method should be 'POST'") {
		t.Errorf("UploadFile() response does not contain error message. Body: %q", body)
	}
}

func TestHandler_ListFiles(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	// Create test files
	testFiles := []string{"file1.txt", "file2.txt"}
	for _, filename := range testFiles {
		path := filepath.Join(nsDir(t, tmpDir, util.DefaultNamespace), filename)
		if err := os.WriteFile(path, []byte("test content"), 0644); err != nil {
			t.Fatalf("Failed to create test file: %v", err)
		}
	}

	req := httptest.NewRequest("GET", "/files", nil)
	w := httptest.NewRecorder()

	h.ListFiles(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("ListFiles() status = %d, want %d", w.Code, http.StatusOK)
	}

	body := w.Body.String()
	if !strings.Contains(body, "FSrv Files") {
		t.Error("ListFiles() response does not contain expected title")
	}
}

func TestHandler_ListFiles_Empty(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	req := httptest.NewRequest("GET", "/files", nil)
	w := httptest.NewRecorder()

	h.ListFiles(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("ListFiles() status = %d, want %d", w.Code, http.StatusOK)
	}

	body := w.Body.String()
	if !strings.Contains(body, "FSrv Files") {
		t.Error("ListFiles() response does not contain expected title")
	}
}

func TestHandler_ListFiles_WrongMethod(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	req := httptest.NewRequest("POST", "/files", nil)
	w := httptest.NewRecorder()

	h.ListFiles(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("ListFiles() status = %d, want %d", w.Code, http.StatusMethodNotAllowed)
	}

	body := html.UnescapeString(w.Body.String())
	if !strings.Contains(body, "HTTP Method should be 'GET'") {
		t.Errorf("ListFiles() response does not contain error message. Body: %q", body)
	}
}

func TestHandler_DeleteFile(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	// Create test file
	filename := "test.txt"
	path := filepath.Join(nsDir(t, tmpDir, util.DefaultNamespace), filename)
	if err := os.WriteFile(path, []byte("test content"), 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	req := httptest.NewRequest("DELETE", "/del?file="+filename, nil)
	w := httptest.NewRecorder()

	h.DeleteFile(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("DeleteFile() status = %d, want %d", w.Code, http.StatusOK)
	}

	body := html.UnescapeString(w.Body.String())
	if !strings.Contains(body, "Deleted file successfully") {
		t.Errorf("DeleteFile() response does not contain success message. Body: %q", body)
	}

	// Verify file was deleted
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("File was not deleted")
	}
}

// TestHandler_DeleteFile_DeleteDisabled verifies that -d is enforced at the API
// level, not merely by hiding the button in the UI.
func TestHandler_DeleteFile_DeleteDisabled(t *testing.T) {
	h, tmpDir := setupTestHandlerWithDelete(t, false)
	defer cleanupTestHandler(t, tmpDir)

	filename := "test.txt"
	path := filepath.Join(nsDir(t, tmpDir, util.DefaultNamespace), filename)
	if err := os.WriteFile(path, []byte("test content"), 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	req := httptest.NewRequest("DELETE", "/del?file="+filename, nil)
	w := httptest.NewRecorder()

	h.DeleteFile(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("DeleteFile() status = %d, want %d", w.Code, http.StatusForbidden)
	}

	// The file must still be there.
	if _, err := os.Stat(path); err != nil {
		t.Errorf("File was deleted although delete is disabled: %v", err)
	}
}

func TestHandler_DeleteFile_NotExists(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	req := httptest.NewRequest("DELETE", "/del?file=nonexistent.txt", nil)
	w := httptest.NewRecorder()

	h.DeleteFile(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("DeleteFile() status = %d, want %d", w.Code, http.StatusNotFound)
	}

	body := html.UnescapeString(w.Body.String())
	if !strings.Contains(body, "file does not exist") {
		t.Errorf("DeleteFile() response does not contain error message. Body: %q", body)
	}
}

// TestHandler_DeleteFile_GetRejected verifies the old GET form is gone, so that
// browser prefetching or a pasted link can no longer delete anything.
func TestHandler_DeleteFile_GetRejected(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	filename := "test.txt"
	path := filepath.Join(nsDir(t, tmpDir, util.DefaultNamespace), filename)
	if err := os.WriteFile(path, []byte("test content"), 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	req := httptest.NewRequest("GET", "/del?file="+filename, nil)
	w := httptest.NewRecorder()

	h.DeleteFile(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("DeleteFile(GET) status = %d, want %d", w.Code, http.StatusMethodNotAllowed)
	}

	if allow := w.Header().Get("Allow"); allow != "DELETE" {
		t.Errorf("DeleteFile(GET) Allow header = %q, want %q", allow, "DELETE")
	}

	body := html.UnescapeString(w.Body.String())
	if !strings.Contains(body, "HTTP Method should be 'DELETE'") {
		t.Errorf("DeleteFile() response does not contain error message. Body: %q", body)
	}

	if _, err := os.Stat(path); err != nil {
		t.Errorf("File was deleted by a GET request: %v", err)
	}
}

func TestHandler_DeleteFile_WrongMethod(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	req := httptest.NewRequest("POST", "/del?file=test.txt", nil)
	w := httptest.NewRecorder()

	h.DeleteFile(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("DeleteFile() status = %d, want %d", w.Code, http.StatusMethodNotAllowed)
	}

	body := html.UnescapeString(w.Body.String())
	if !strings.Contains(body, "HTTP Method should be 'DELETE'") {
		t.Errorf("DeleteFile() response does not contain error message. Body: %q", body)
	}
}

func TestHandler_DownloadFile(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	// Create test file
	filename := "test.txt"
	path := filepath.Join(nsDir(t, tmpDir, util.DefaultNamespace), filename)
	content := []byte("test content")
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	req := httptest.NewRequest("GET", "/download?file="+filename, nil)
	w := httptest.NewRecorder()

	h.DownloadFile(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("DownloadFile() status = %d, want %d", w.Code, http.StatusOK)
	}

	// Check Content-Disposition header
	contentDisposition := w.Header().Get("Content-Disposition")
	if !strings.Contains(contentDisposition, "attachment") {
		t.Error("DownloadFile() response does not contain Content-Disposition header")
	}

	// Check Content-Type header
	contentType := w.Header().Get("Content-Type")
	if contentType != "application/octet-stream" {
		t.Errorf("DownloadFile() Content-Type = %s, want application/octet-stream", contentType)
	}

	// Check file content
	body := w.Body.Bytes()
	if !bytes.Equal(body, content) {
		t.Error("DownloadFile() response content does not match file content")
	}
}

// TestHandler_DownloadFile_ContentDispositionASCII pins the plain-ASCII case,
// which must stay byte-identical to the old behaviour for curl -OJ users.
func TestHandler_DownloadFile_ContentDispositionASCII(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	filename := "test.txt"
	if err := os.WriteFile(filepath.Join(nsDir(t, tmpDir, util.DefaultNamespace), filename), []byte("x"), 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	req := httptest.NewRequest("GET", "/download?file="+filename, nil)
	w := httptest.NewRecorder()
	h.DownloadFile(w, req)

	cd := w.Header().Get("Content-Disposition")
	if !strings.Contains(cd, `filename="test.txt"`) {
		t.Errorf("Content-Disposition = %q, want it to contain filename=\"test.txt\"", cd)
	}
	if strings.Contains(cd, "filename*=") {
		t.Errorf("Content-Disposition = %q, should not use RFC 5987 encoding for plain ASCII", cd)
	}
}

// TestHandler_DownloadFile_ContentDispositionUnicode verifies both parameters
// are emitted. The plain filename must carry the real name — curl's -OJ ignores
// filename* and would save the file as "__.txt" without it.
func TestHandler_DownloadFile_ContentDispositionUnicode(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	filename := "中文.txt"
	if err := os.WriteFile(filepath.Join(nsDir(t, tmpDir, util.DefaultNamespace), filename), []byte("x"), 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	req := httptest.NewRequest("GET", "/download?file="+url.QueryEscape(filename), nil)
	w := httptest.NewRecorder()
	h.DownloadFile(w, req)

	cd := w.Header().Get("Content-Disposition")
	if !strings.Contains(cd, "filename*=utf-8''") {
		t.Errorf("Content-Disposition = %q, want it to contain an RFC 5987 filename*", cd)
	}
	// curl -OJ (verified against 8.4.0) reads only the plain filename, so it
	// must hold the real name rather than an ASCII-substituted one.
	if !strings.Contains(cd, `filename="`+filename+`"`) {
		t.Errorf("Content-Disposition = %q, want plain filename to carry %q for curl -OJ", cd, filename)
	}
}

// TestHandler_DownloadFile_ContentDispositionInjection makes sure a name with
// quotes or control characters cannot break out of the header value.
func TestHandler_DownloadFile_ContentDispositionInjection(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	// A base name that survives SafeFileName but contains a quote.
	filename := `ev"il.txt`
	if err := os.WriteFile(filepath.Join(nsDir(t, tmpDir, util.DefaultNamespace), filename), []byte("x"), 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	req := httptest.NewRequest("GET", "/download?file="+url.QueryEscape(filename), nil)
	w := httptest.NewRecorder()
	h.DownloadFile(w, req)

	cd := w.Header().Get("Content-Disposition")
	if !strings.Contains(cd, `filename="ev\"il.txt"`) {
		t.Errorf("Content-Disposition = %q, want the quote to be escaped", cd)
	}
}

// TestHandler_DownloadFile_ContentDispositionSanitized ensures the name we
// advertise matches the file we actually serve: the sanitised base name, never
// the raw query value.
func TestHandler_DownloadFile_ContentDispositionSanitized(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	if err := os.WriteFile(filepath.Join(nsDir(t, tmpDir, util.DefaultNamespace), "test.txt"), []byte("x"), 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	req := httptest.NewRequest("GET", "/download?file="+url.QueryEscape("../test.txt"), nil)
	w := httptest.NewRecorder()
	h.DownloadFile(w, req)

	cd := w.Header().Get("Content-Disposition")
	if strings.Contains(cd, "..") {
		t.Errorf("Content-Disposition = %q, must not leak the traversal path", cd)
	}
	if !strings.Contains(cd, `filename="test.txt"`) {
		t.Errorf("Content-Disposition = %q, want filename=\"test.txt\"", cd)
	}
}

func TestHandler_DownloadFile_NotExists(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	req := httptest.NewRequest("GET", "/download?file=nonexistent.txt", nil)
	w := httptest.NewRecorder()

	h.DownloadFile(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("DownloadFile() status = %d, want %d", w.Code, http.StatusNotFound)
	}

	body := html.UnescapeString(w.Body.String())
	if !strings.Contains(body, "file does not exist") {
		t.Errorf("DownloadFile() response does not contain error message. Body: %q", body)
	}
}

func TestHandler_DownloadFile_WrongMethod(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	req := httptest.NewRequest("POST", "/download?file=test.txt", nil)
	w := httptest.NewRecorder()

	h.DownloadFile(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("DownloadFile() status = %d, want %d", w.Code, http.StatusMethodNotAllowed)
	}

	body := html.UnescapeString(w.Body.String())
	if !strings.Contains(body, "HTTP Method should be 'GET'") {
		t.Errorf("DownloadFile() response does not contain error message. Body: %q", body)
	}
}

// TestHandler_NamespaceIsolation verifies that a file in one namespace is not
// reachable from another, and that names are case-insensitive.
func TestHandler_NamespaceIsolation(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	content := []byte("teamA secret")
	if err := os.WriteFile(filepath.Join(nsDir(t, tmpDir, "teama"), "secret.txt"), content, 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	tests := []struct {
		name       string
		url        string
		wantStatus int
	}{
		{name: "own namespace", url: "/download?file=secret.txt&ns=teamA", wantStatus: http.StatusOK},
		{name: "case insensitive", url: "/download?file=secret.txt&ns=TEAMA", wantStatus: http.StatusOK},
		{name: "other namespace", url: "/download?file=secret.txt&ns=teamB", wantStatus: http.StatusNotFound},
		{name: "default namespace", url: "/download?file=secret.txt", wantStatus: http.StatusNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", tt.url, nil)
			w := httptest.NewRecorder()
			h.DownloadFile(w, req)

			if w.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", w.Code, tt.wantStatus)
			}
			if tt.wantStatus == http.StatusOK && !bytes.Equal(w.Body.Bytes(), content) {
				t.Errorf("body = %q, want %q", w.Body.String(), content)
			}
		})
	}
}

// TestHandler_DefaultNamespace verifies that the reserved default namespace is
// reachable both implicitly (no ns parameter) and explicitly (?ns=default),
// which is what keeps pre-namespace curl scripts working.
func TestHandler_DefaultNamespace(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	content := []byte("shared")
	if err := os.WriteFile(filepath.Join(nsDir(t, tmpDir, util.DefaultNamespace), "shared.txt"), content, 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	for _, url := range []string{
		"/download?file=shared.txt",
		"/download?file=shared.txt&ns=",
		"/download?file=shared.txt&ns=default",
		"/download?file=shared.txt&ns=Default",
	} {
		req := httptest.NewRequest("GET", url, nil)
		w := httptest.NewRecorder()
		h.DownloadFile(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("%s: status = %d, want %d", url, w.Code, http.StatusOK)
		}
		if !bytes.Equal(w.Body.Bytes(), content) {
			t.Errorf("%s: body = %q, want %q", url, w.Body.String(), content)
		}
	}
}

// TestHandler_InvalidNamespace verifies that a bad namespace is rejected
// outright instead of silently falling back to the shared default area.
func TestHandler_InvalidNamespace(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	// A file that must remain untouched by any of the attempts below.
	if err := os.WriteFile(filepath.Join(nsDir(t, tmpDir, util.DefaultNamespace), "shared.txt"), []byte("x"), 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	bad := []string{"..", ".", "a/b", `a\b`, "a b", "团队"}
	for _, ns := range bad {
		t.Run(ns, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/download?file=shared.txt&ns="+url.QueryEscape(ns), nil)
			w := httptest.NewRecorder()
			h.DownloadFile(w, req)

			if w.Code != http.StatusBadRequest {
				t.Errorf("ns=%q: status = %d, want %d", ns, w.Code, http.StatusBadRequest)
			}
		})
	}
}

// TestHandler_DeleteFile_Namespace verifies deletion is scoped to the namespace
// in the request rather than reaching into another one.
func TestHandler_DeleteFile_Namespace(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	target := filepath.Join(nsDir(t, tmpDir, util.DefaultNamespace), "shared.txt")
	if err := os.WriteFile(target, []byte("x"), 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	// Deleting the same name from another namespace must not touch it.
	req := httptest.NewRequest("DELETE", "/del?file=shared.txt&ns=teamB", nil)
	w := httptest.NewRecorder()
	h.DeleteFile(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", w.Code, http.StatusNotFound)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("default-namespace file was affected by a teamB delete: %v", err)
	}

	// The rightful namespace can delete it.
	req = httptest.NewRequest("DELETE", "/del?file=shared.txt", nil)
	w = httptest.NewRecorder()
	h.DeleteFile(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Error("file was not deleted from its own namespace")
	}
}

// TestHandler_DeleteFile_InfoKeepsNamespace guards against a regression where
// the post-delete info page rendered without Ns, so its "File List" link fell
// back to the default namespace.
func TestHandler_DeleteFile_InfoKeepsNamespace(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	filename := "test.txt"
	if err := os.WriteFile(filepath.Join(nsDir(t, tmpDir, "teama"), filename), []byte("x"), 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	req := httptest.NewRequest("DELETE", "/del?file="+filename+"&ns=teamA", nil)
	w := httptest.NewRecorder()
	h.DeleteFile(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusOK)
	}
	if body := w.Body.String(); !strings.Contains(body, "ns=teama") {
		t.Errorf("info page lost the namespace: %q", body)
	}
}

// TestHandler_ListFiles_OpensFirstNamespace verifies the listing page opens
// the first namespace in name order when no ns is given, and offers all of them.
func TestHandler_ListFiles_OpensFirstNamespace(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	nsDir(t, tmpDir, "zzz")
	nsDir(t, tmpDir, "aaa")

	for _, path := range []string{"/", "/files"} {
		req := httptest.NewRequest("GET", path, nil)
		w := httptest.NewRecorder()
		h.ListFiles(w, req)

		body := w.Body.String()
		if !strings.Contains(body, "|ns=aaa|") {
			t.Errorf("%s: should open the first namespace 'aaa'. Body: %q", path, body)
		}
		// The test store also holds the templates dir, so assert ordering
		// rather than an exact list: every namespace present, in name order.
		aaa := strings.Index(body, "aaa,")
		def := strings.Index(body, "default,")
		zzz := strings.Index(body, "zzz,")
		if aaa < 0 || def < 0 || zzz < 0 {
			t.Errorf("%s: selector is missing a namespace. Body: %q", path, body)
		} else if !(aaa < def && def < zzz) {
			t.Errorf("%s: namespaces are not sorted by name. Body: %q", path, body)
		}
	}
}

// TestHandler_ListFiles_ExplicitNamespace verifies an explicit ns, including an
// explicit default, is honoured rather than replaced by the first namespace.
func TestHandler_ListFiles_ExplicitNamespace(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	nsDir(t, tmpDir, "aaa")

	for ns, want := range map[string]string{"default": "default", "TeamB": "teamb"} {
		req := httptest.NewRequest("GET", "/files?ns="+ns, nil)
		w := httptest.NewRecorder()
		h.ListFiles(w, req)

		body := w.Body.String()
		if !strings.Contains(body, "|ns="+want+"|") {
			t.Errorf("ns=%s: page opened the wrong namespace. Body: %q", ns, body)
		}
		// A namespace without a directory yet must still appear in the selector.
		if !strings.Contains(body, want+",") {
			t.Errorf("ns=%s: selector does not include the current namespace. Body: %q", ns, body)
		}
	}
}

// multipartUpload builds an upload request. A non-empty formNs is sent as the
// ns form field, the way the upload page submits it.
func multipartUpload(t *testing.T, url, formNs, filename, content string) *http.Request {
	t.Helper()
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	if formNs != "" {
		if err := writer.WriteField("ns", formNs); err != nil {
			t.Fatalf("Failed to write ns field: %v", err)
		}
	}
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("Failed to create form file: %v", err)
	}
	part.Write([]byte(content))
	writer.Close()

	req := httptest.NewRequest("POST", url, body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req
}

// TestHandler_UploadFile_FormNamespace verifies the namespace chosen or typed
// on the upload page, sent as a form field, decides where the file is stored.
func TestHandler_UploadFile_FormNamespace(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	w := httptest.NewRecorder()
	h.UploadFile(w, multipartUpload(t, "/upload", "NewTeam", "a.txt", "x"))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d. Body: %q", w.Code, http.StatusOK, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(tmpDir, "newteam", "a.txt")); err != nil {
		t.Errorf("file not stored in the typed namespace: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tmpDir, util.DefaultNamespace, "a.txt")); err == nil {
		t.Error("file must not also land in the default namespace")
	}
}

// TestHandler_UploadFile_QueryNamespaceWins verifies an explicit ?ns= keeps
// priority over the form field, so existing URLs and scripts behave as before.
func TestHandler_UploadFile_QueryNamespaceWins(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	w := httptest.NewRecorder()
	h.UploadFile(w, multipartUpload(t, "/upload?ns=teama", "teamb", "a.txt", "x"))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusOK)
	}
	if _, err := os.Stat(filepath.Join(tmpDir, "teama", "a.txt")); err != nil {
		t.Errorf("file not stored in the query namespace: %v", err)
	}
}

// TestHandler_UploadFile_InvalidFormNamespace verifies a bad typed name is
// rejected and nothing is written, rather than falling back to default.
func TestHandler_UploadFile_InvalidFormNamespace(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	w := httptest.NewRecorder()
	h.UploadFile(w, multipartUpload(t, "/upload", "../etc", "a.txt", "x"))

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
	if _, err := os.Stat(filepath.Join(tmpDir, util.DefaultNamespace, "a.txt")); err == nil {
		t.Error("file was written to default despite an invalid namespace")
	}
}

// TestHandler_UploadPage_ListsNamespaces verifies the upload page offers the
// existing namespaces and pre-fills the current one.
func TestHandler_UploadPage_ListsNamespaces(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	nsDir(t, tmpDir, "teama")

	req := httptest.NewRequest("GET", "/toUpload?ns=teamA", nil)
	w := httptest.NewRecorder()
	h.UploadPage(w, req)

	body := w.Body.String()
	if !strings.Contains(body, "|ns=teama|") {
		t.Errorf("upload page should pre-fill the current namespace. Body: %q", body)
	}
	if !strings.Contains(body, "default,") || !strings.Contains(body, "teama,") {
		t.Errorf("upload page should list existing namespaces. Body: %q", body)
	}
}

func TestHandler_RegisterRoutes(t *testing.T) {
	h, tmpDir := setupTestHandler(t)
	defer cleanupTestHandler(t, tmpDir)

	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	// Test that routes are registered
	routes := []string{
		"/toUpload",
		"/upload",
		"/files",
		"/download",
		"/del",
		"/",
	}

	for _, route := range routes {
		req := httptest.NewRequest("GET", route, nil)
		w := httptest.NewRecorder()

		mux.ServeHTTP(w, req)

		// All routes should return a response (even if it's an error page)
		if w.Code == 0 {
			t.Errorf("Route %s is not registered", route)
		}
	}
}

// BenchmarkHandler_UploadFile benchmarks the UploadFile handler
func BenchmarkHandler_UploadFile(b *testing.B) {
	h, tmpDir := setupTestHandler(b)
	defer cleanupTestHandler(b, tmpDir)

	content := bytes.Repeat([]byte("test"), 1024*1024) // 4MB

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		body := &bytes.Buffer{}
		writer := multipart.NewWriter(body)
		part, _ := writer.CreateFormFile("file", "test.txt")
		part.Write(content)
		writer.Close()

		req := httptest.NewRequest("POST", "/upload", body)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		w := httptest.NewRecorder()

		h.UploadFile(w, req)

		// Clean up uploaded file
		os.Remove(filepath.Join(tmpDir, "test.txt"))
	}
}

// BenchmarkHandler_ListFiles benchmarks the ListFiles handler
func BenchmarkHandler_ListFiles(b *testing.B) {
	h, tmpDir := setupTestHandler(b)
	defer cleanupTestHandler(b, tmpDir)

	// Create test files
	for i := 0; i < 100; i++ {
		filename := filepath.Join(tmpDir, "file"+string(rune(i))+".txt")
		os.WriteFile(filename, []byte("test content"), 0644)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest("GET", "/files", nil)
		w := httptest.NewRecorder()
		h.ListFiles(w, req)
	}
}

// ExampleHandler_UploadFile demonstrates how to upload a file via HTTP
func ExampleHandler_UploadFile() {
	// This is a simplified example showing the concept
	// In real usage, you would use an HTTP client to make the request

	// Create multipart form
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, _ := writer.CreateFormFile("file", "test.txt")
	part.Write([]byte("Hello, World!"))
	writer.Close()

	// Create request
	req, _ := http.NewRequest("POST", "/upload", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())

	// In real usage, you would send this request to the server
	_ = req
}
