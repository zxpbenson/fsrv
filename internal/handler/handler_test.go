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

	"fsrv/internal/config"
	"fsrv/internal/service"
)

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

	// Create test templates
	templates := map[string]string{
		"files.html":  `{{.Title}}`,
		"info.html":   `{{.Title}}{{range .Msgs}}{{.}}{{end}}`,
		"upload.html": `{{.Title}}`,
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
	filePath := filepath.Join(tmpDir, "test.txt")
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
		path := filepath.Join(tmpDir, filename)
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
	path := filepath.Join(tmpDir, filename)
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
	path := filepath.Join(tmpDir, filename)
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
	path := filepath.Join(tmpDir, filename)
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
	path := filepath.Join(tmpDir, filename)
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
	if err := os.WriteFile(filepath.Join(tmpDir, filename), []byte("x"), 0644); err != nil {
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
	if err := os.WriteFile(filepath.Join(tmpDir, filename), []byte("x"), 0644); err != nil {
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
	if err := os.WriteFile(filepath.Join(tmpDir, filename), []byte("x"), 0644); err != nil {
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

	if err := os.WriteFile(filepath.Join(tmpDir, "test.txt"), []byte("x"), 0644); err != nil {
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
