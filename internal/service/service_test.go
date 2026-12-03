package service

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/zxpbenson/fsrv/internal/config"
	"github.com/zxpbenson/fsrv/internal/util"
)

// setupTestService creates a temporary directory and a service instance for testing.
// It accepts testing.TB interface to support both *testing.T and *testing.B
func setupTestService(t testing.TB) (*Service, string) {
	// Create temporary directory for testing
	tmpDir, err := os.MkdirTemp("", "fsrv-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}

	cfg := &config.Config{
		Port:     "8080",
		DelAble:  true,
		Hostname: "localhost",
		Store:    tmpDir,
		Max:      32,
	}

	svc := New(cfg)
	return svc, tmpDir
}

// cleanupTestService removes the temporary directory
func cleanupTestService(t testing.TB, tmpDir string) {
	if err := os.RemoveAll(tmpDir); err != nil {
		t.Logf("Failed to cleanup temp dir: %v", err)
	}
}

// nsDir returns the store directory of a namespace, creating it so a test can
// place files there directly instead of going through UploadFile.
func nsDir(t testing.TB, store, ns string) string {
	dir := filepath.Join(store, ns)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("Failed to create namespace dir: %v", err)
	}
	return dir
}

func TestNew(t *testing.T) {
	cfg := &config.Config{
		Port:     "8080",
		DelAble:  true,
		Hostname: "localhost",
		Store:    "./store",
		Max:      32,
	}

	svc := New(cfg)
	if svc == nil {
		t.Error("New() returned nil")
	}

	if svc.cfg != cfg {
		t.Error("New() did not set config correctly")
	}
}

func TestService_ListFiles(t *testing.T) {
	svc, tmpDir := setupTestService(t)
	defer cleanupTestService(t, tmpDir)

	// Create test files
	testFiles := []string{"file1.txt", "file2.txt", "file3.txt"}
	dir := nsDir(t, tmpDir, util.DefaultNamespace)
	for _, filename := range testFiles {
		path := filepath.Join(dir, filename)
		if err := os.WriteFile(path, []byte("test content"), 0644); err != nil {
			t.Fatalf("Failed to create test file: %v", err)
		}
		// Add delay to ensure different modification times
		time.Sleep(10 * time.Millisecond)
	}

	// Create a subdirectory (should be ignored)
	subDir := filepath.Join(dir, "subdir")
	if err := os.Mkdir(subDir, 0755); err != nil {
		t.Fatalf("Failed to create subdirectory: %v", err)
	}

	files, err := svc.ListFiles(util.DefaultNamespace)
	if err != nil {
		t.Errorf("ListFiles() error = %v", err)
		return
	}

	if len(files) != len(testFiles) {
		t.Errorf("ListFiles() returned %d files, want %d", len(files), len(testFiles))
	}

	// Verify files are sorted by modification time (newest first)
	for i := 0; i < len(files)-1; i++ {
		if files[i].Filename == testFiles[0] {
			// First file should be file1.txt (oldest)
			t.Error("Files should be sorted by modification time (newest first)")
		}
	}
}

func TestService_ListNamespaces(t *testing.T) {
	svc, tmpDir := setupTestService(t)
	defer cleanupTestService(t, tmpDir)

	// Directories in the store are namespaces; anything else is ignored.
	for _, name := range []string{"teamb", "default", "team-a"} {
		nsDir(t, tmpDir, name)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "stray.txt"), []byte("x"), 0644); err != nil {
		t.Fatalf("Failed to create stray file: %v", err)
	}
	// Not addressable as-is, so it must not be offered.
	if err := os.Mkdir(filepath.Join(tmpDir, "Bad Name"), 0755); err != nil {
		t.Fatalf("Failed to create invalid dir: %v", err)
	}
	if err := os.Mkdir(filepath.Join(tmpDir, "TeamX"), 0755); err != nil {
		t.Fatalf("Failed to create non-canonical dir: %v", err)
	}

	got, err := svc.ListNamespaces()
	if err != nil {
		t.Fatalf("ListNamespaces() error = %v", err)
	}

	want := []string{"default", "team-a", "teamb"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ListNamespaces() = %v, want %v", got, want)
	}
}

// TestService_ListNamespaces_Sorted verifies the list is purely alphabetical,
// so a namespace sorting before "default" comes first.
func TestService_ListNamespaces_Sorted(t *testing.T) {
	svc, tmpDir := setupTestService(t)
	defer cleanupTestService(t, tmpDir)

	nsDir(t, tmpDir, "aaa")
	nsDir(t, tmpDir, "zzz")

	got, err := svc.ListNamespaces()
	if err != nil {
		t.Fatalf("ListNamespaces() error = %v", err)
	}

	want := []string{"aaa", "default", "zzz"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ListNamespaces() = %v, want %v", got, want)
	}
}

// TestService_ListNamespaces_EmptyStore verifies the default namespace is
// always listed, even before its directory exists.
func TestService_ListNamespaces_EmptyStore(t *testing.T) {
	svc, tmpDir := setupTestService(t)
	defer cleanupTestService(t, tmpDir)

	got, err := svc.ListNamespaces()
	if err != nil {
		t.Fatalf("ListNamespaces() error = %v", err)
	}

	want := []string{"default"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ListNamespaces() = %v, want %v", got, want)
	}
}

func TestService_ListFiles_Empty(t *testing.T) {
	svc, tmpDir := setupTestService(t)
	defer cleanupTestService(t, tmpDir)

	// No namespace directory exists yet: an unknown namespace is simply empty.
	files, err := svc.ListFiles(util.DefaultNamespace)
	if err != nil {
		t.Errorf("ListFiles() error = %v", err)
		return
	}

	if len(files) != 0 {
		t.Errorf("ListFiles() returned %d files, want 0", len(files))
	}
}

func TestService_UploadFile(t *testing.T) {
	svc, tmpDir := setupTestService(t)
	defer cleanupTestService(t, tmpDir)

	filename := "test.txt"
	content := []byte("test content")
	reader := bytes.NewReader(content)

	size, err := svc.UploadFile(util.DefaultNamespace, filename, reader)
	if err != nil {
		t.Errorf("UploadFile() error = %v", err)
		return
	}

	if size != int64(len(content)) {
		t.Errorf("UploadFile() returned size %d, want %d", size, len(content))
	}

	// Verify file exists
	path := filepath.Join(tmpDir, util.DefaultNamespace, filename)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Error("Uploaded file does not exist")
	}

	// Verify file content
	data, err := os.ReadFile(path)
	if err != nil {
		t.Errorf("Failed to read uploaded file: %v", err)
	}

	if !bytes.Equal(data, content) {
		t.Error("Uploaded file content does not match")
	}
}

func TestService_UploadFile_AlreadyExists(t *testing.T) {
	svc, tmpDir := setupTestService(t)
	defer cleanupTestService(t, tmpDir)

	filename := "test.txt"
	path := filepath.Join(nsDir(t, tmpDir, util.DefaultNamespace), filename)
	if err := os.WriteFile(path, []byte("existing"), 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	reader := bytes.NewReader([]byte("new content"))
	_, err := svc.UploadFile(util.DefaultNamespace, filename, reader)
	if err == nil {
		t.Error("UploadFile() should return error when file already exists")
	}
	if !errors.Is(err, ErrConflict) {
		t.Errorf("UploadFile() error should wrap ErrConflict, got: %v", err)
	}
}

func TestService_UploadFile_PathTraversal(t *testing.T) {
	svc, tmpDir := setupTestService(t)
	defer cleanupTestService(t, tmpDir)

	// Try to upload with path traversal
	filename := "../test.txt"
	content := []byte("test content")
	reader := bytes.NewReader(content)

	_, err := svc.UploadFile(util.DefaultNamespace, filename, reader)
	if err != nil {
		t.Errorf("UploadFile() error = %v", err)
	}

	// Verify file was saved in the namespace directory (not parent)
	path := filepath.Join(tmpDir, util.DefaultNamespace, "test.txt")
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Error("File was not saved in the correct directory")
	}
}

func TestService_DeleteFile(t *testing.T) {
	svc, tmpDir := setupTestService(t)
	defer cleanupTestService(t, tmpDir)

	filename := "test.txt"
	path := filepath.Join(nsDir(t, tmpDir, util.DefaultNamespace), filename)
	if err := os.WriteFile(path, []byte("test content"), 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	err := svc.DeleteFile(util.DefaultNamespace, filename)
	if err != nil {
		t.Errorf("DeleteFile() error = %v", err)
		return
	}

	// Verify file was deleted
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("File was not deleted")
	}
}

func TestService_DeleteFile_NotExists(t *testing.T) {
	svc, tmpDir := setupTestService(t)
	defer cleanupTestService(t, tmpDir)

	err := svc.DeleteFile(util.DefaultNamespace, "nonexistent.txt")
	if err == nil {
		t.Error("DeleteFile() should return error when file does not exist")
	}
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("DeleteFile() error should wrap ErrNotFound, got: %v", err)
	}
}

func TestService_DeleteFile_Directory(t *testing.T) {
	svc, tmpDir := setupTestService(t)
	defer cleanupTestService(t, tmpDir)

	// Create a directory
	dirname := "testdir"
	path := filepath.Join(nsDir(t, tmpDir, util.DefaultNamespace), dirname)
	if err := os.Mkdir(path, 0755); err != nil {
		t.Fatalf("Failed to create test directory: %v", err)
	}

	err := svc.DeleteFile(util.DefaultNamespace, dirname)
	if err == nil {
		t.Error("DeleteFile() should return error when trying to delete a directory")
	}
	if !errors.Is(err, ErrInvalidPath) {
		t.Errorf("DeleteFile() error should wrap ErrInvalidPath, got: %v", err)
	}
}

func TestService_OpenFile(t *testing.T) {
	svc, tmpDir := setupTestService(t)
	defer cleanupTestService(t, tmpDir)

	filename := "test.txt"
	content := []byte("test content")
	path := filepath.Join(nsDir(t, tmpDir, util.DefaultNamespace), filename)
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	file, err := svc.OpenFile(util.DefaultNamespace, filename)
	if err != nil {
		t.Errorf("OpenFile() error = %v", err)
		return
	}
	defer file.Close()

	// Read content from file
	readContent, err := io.ReadAll(file)
	if err != nil {
		t.Errorf("Failed to read from opened file: %v", err)
	}

	if !bytes.Equal(readContent, content) {
		t.Errorf("OpenFile() content = %s, want %s", readContent, content)
	}
}

func TestService_OpenFile_NotExists(t *testing.T) {
	svc, tmpDir := setupTestService(t)
	defer cleanupTestService(t, tmpDir)

	_, err := svc.OpenFile(util.DefaultNamespace, "nonexistent.txt")
	if err == nil {
		t.Error("OpenFile() should return error when file does not exist")
	}
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("OpenFile() error should wrap ErrNotFound, got: %v", err)
	}
}

func TestService_OpenFile_Directory(t *testing.T) {
	svc, tmpDir := setupTestService(t)
	defer cleanupTestService(t, tmpDir)

	dirname := "testdir"
	path := filepath.Join(nsDir(t, tmpDir, util.DefaultNamespace), dirname)
	if err := os.Mkdir(path, 0755); err != nil {
		t.Fatalf("Failed to create test directory: %v", err)
	}

	_, err := svc.OpenFile(util.DefaultNamespace, dirname)
	if err == nil {
		t.Error("OpenFile() should return error when path is a directory")
	}
	if !errors.Is(err, ErrInvalidPath) {
		t.Errorf("OpenFile() error should wrap ErrInvalidPath, got: %v", err)
	}
}

func TestService_GetMaxUploadSize(t *testing.T) {
	cfg := &config.Config{
		Port:     "8080",
		DelAble:  true,
		Hostname: "localhost",
		Store:    "./store",
		Max:      32,
	}

	svc := New(cfg)
	expected := int64(1 << 32) // 4GB

	if size := svc.GetMaxUploadSize(); size != expected {
		t.Errorf("GetMaxUploadSize() = %d, want %d", size, expected)
	}
}

func TestService_GetMaxUploadSizeHuman(t *testing.T) {
	cfg := &config.Config{
		Port:     "8080",
		DelAble:  true,
		Hostname: "localhost",
		Store:    "./store",
		Max:      32,
	}

	svc := New(cfg)
	expected := "4.0 GB"

	if size := svc.GetMaxUploadSizeHuman(); size != expected {
		t.Errorf("GetMaxUploadSizeHuman() = %s, want %s", size, expected)
	}
}

func TestService_IsDeleteEnabled(t *testing.T) {
	tests := []struct {
		name     string
		delAble  bool
		expected bool
	}{
		{
			name:     "delete enabled",
			delAble:  true,
			expected: true,
		},
		{
			name:     "delete disabled",
			delAble:  false,
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &config.Config{
				Port:     "8080",
				DelAble:  tt.delAble,
				Hostname: "localhost",
				Store:    "./store",
				Max:      32,
			}

			svc := New(cfg)
			if enabled := svc.IsDeleteEnabled(); enabled != tt.expected {
				t.Errorf("IsDeleteEnabled() = %v, want %v", enabled, tt.expected)
			}
		})
	}
}

func TestService_GetServerInfo(t *testing.T) {
	cfg := &config.Config{
		Port:     "8080",
		DelAble:  true,
		Hostname: "test-server",
		Store:    "./store",
		Max:      32,
	}

	svc := New(cfg)
	hostname, port, maxSize := svc.GetServerInfo()

	if hostname != "test-server" {
		t.Errorf("GetServerInfo() hostname = %s, want test-server", hostname)
	}

	if port != "8080" {
		t.Errorf("GetServerInfo() port = %s, want 8080", port)
	}

	if maxSize != "4.0 GB" {
		t.Errorf("GetServerInfo() maxSize = %s, want 4.0 GB", maxSize)
	}
}

func TestGetCurrentTime(t *testing.T) {
	timeStr := GetCurrentTime()
	if timeStr == "" {
		t.Error("GetCurrentTime() returned empty string")
	}

	// Try to parse the time to verify format
	_, err := time.Parse("2006-01-02 15:04:05", timeStr)
	if err != nil {
		t.Errorf("GetCurrentTime() returned invalid time format: %v", err)
	}
}

// BenchmarkService_ListFiles benchmarks the ListFiles method
func BenchmarkService_ListFiles(b *testing.B) {
	svc, tmpDir := setupTestService(b)
	defer cleanupTestService(b, tmpDir)

	// Create test files
	dir := nsDir(b, tmpDir, util.DefaultNamespace)
	for i := 0; i < 100; i++ {
		filename := filepath.Join(dir, "file"+string(rune(i))+".txt")
		if err := os.WriteFile(filename, []byte("test content"), 0644); err != nil {
			b.Fatalf("Failed to create test file: %v", err)
		}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		svc.ListFiles(util.DefaultNamespace)
	}
}

// BenchmarkService_UploadFile benchmarks the UploadFile method
func BenchmarkService_UploadFile(b *testing.B) {
	svc, tmpDir := setupTestService(b)
	defer cleanupTestService(b, tmpDir)

	content := bytes.Repeat([]byte("test"), 1024*1024) // 4MB

	dir := nsDir(b, tmpDir, util.DefaultNamespace)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		filename := "test.txt"
		reader := bytes.NewReader(content)
		svc.UploadFile(util.DefaultNamespace, filename, reader)
		os.Remove(filepath.Join(dir, filename))
	}
}

// ExampleService_ListFiles demonstrates how to list files
func ExampleService_ListFiles() {
	// Create a temporary directory for the example
	tmpDir, err := os.MkdirTemp("", "fsrv-example-*")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(tmpDir)

	cfg := &config.Config{
		Port:     "8080",
		DelAble:  true,
		Hostname: "localhost",
		Store:    tmpDir,
		Max:      32,
	}

	svc := New(cfg)

	// Create a dummy file for listing
	if err := os.MkdirAll(filepath.Join(tmpDir, util.DefaultNamespace), 0755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, util.DefaultNamespace, "example.txt"), []byte("content"), 0644); err != nil {
		panic(err)
	}

	files, err := svc.ListFiles(util.DefaultNamespace)
	if err != nil {
		panic(err)
	}

	for _, file := range files {
		fmt.Printf("%s (%s)\n", file.Filename, file.Size)
	}
	// Output: example.txt (7 B)
}

// ExampleService_UploadFile demonstrates how to upload a file
func ExampleService_UploadFile() {
	// Create a temporary directory for the example
	tmpDir, err := os.MkdirTemp("", "fsrv-example-*")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(tmpDir)

	cfg := &config.Config{
		Port:     "8080",
		DelAble:  true,
		Hostname: "localhost",
		Store:    tmpDir,
		Max:      32,
	}

	svc := New(cfg)
	content := []byte("Hello, World!")
	reader := bytes.NewReader(content)

	size, err := svc.UploadFile(util.DefaultNamespace, "hello.txt", reader)
	if err != nil {
		panic(err)
	}

	fmt.Printf("Uploaded %d bytes\n", size)
	// Output: Uploaded 13 bytes
}
