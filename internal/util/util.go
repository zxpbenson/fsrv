package util

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DefaultNamespace is the reserved namespace used when a request omits ?ns=.
// It maps to a real subdirectory of the store so that every file lives under
// exactly one namespace, with no special case for the shared area.
const DefaultNamespace = "default"

// maxNamespaceLen keeps namespace names comfortably below filesystem limits.
const maxNamespaceLen = 64

// reservedDeviceNames are rejected because Windows refuses to create them as
// directories, which would make the store behave differently per platform.
var reservedDeviceNames = map[string]bool{
	"con": true, "prn": true, "aux": true, "nul": true,
	"com1": true, "com2": true, "com3": true, "com4": true, "com5": true,
	"com6": true, "com7": true, "com8": true, "com9": true,
	"lpt1": true, "lpt2": true, "lpt3": true, "lpt4": true, "lpt5": true,
	"lpt6": true, "lpt7": true, "lpt8": true, "lpt9": true,
}

// SafeNamespace validates a namespace name and returns its canonical form.
//
// An empty or blank value means the default namespace. Names are lowercased so
// that teamA and TeamA cannot land in two different directories on case
// sensitive filesystems but collide on macOS and Windows. Anything that could
// escape the store (".", "..", separators) or that the platform cannot create
// is rejected rather than sanitised, so a typo can never silently fall back
// into the shared default namespace.
func SafeNamespace(ns string) (string, error) {
	ns = strings.ToLower(strings.TrimSpace(ns))
	if ns == "" {
		return DefaultNamespace, nil
	}

	if len(ns) > maxNamespaceLen {
		return "", fmt.Errorf("invalid namespace: too long (%d characters, max %d)", len(ns), maxNamespaceLen)
	}

	if ns == "." || ns == ".." {
		return "", fmt.Errorf("invalid namespace %q", ns)
	}

	for _, r := range ns {
		ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-'
		if !ok {
			return "", fmt.Errorf("invalid namespace %q: only letters, digits, '.', '_' and '-' are allowed", ns)
		}
	}

	// Windows reserves device names even with an extension, so check the part
	// before the first dot.
	base := ns
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	if reservedDeviceNames[base] {
		return "", fmt.Errorf("invalid namespace %q: reserved device name", ns)
	}

	return ns, nil
}

// HumanReadableSize converts bytes to human readable format
func HumanReadableSize(size int64) string {
	const unit = 1024
	if size < unit {
		return fmt.Sprintf("%d B", size)
	}
	div, exp := int64(unit), 0
	for n := size / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(size)/float64(div), "KMGTPE"[exp])
}

// CheckAndCreateDir checks if a directory exists and creates it if it doesn't
func CheckAndCreateDir(dir string) error {
	_, err := os.Stat(dir)
	if os.IsNotExist(err) {
		err := os.MkdirAll(dir, 0755)
		if err != nil {
			return fmt.Errorf("failed to create directory: %w", err)
		}
		fmt.Printf("Directory created: %s\n", dir)
	} else if err != nil {
		return fmt.Errorf("failed to check directory: %w", err)
	} else {
		fmt.Printf("Directory already exists: %s\n", dir)
	}
	return nil
}

// PrepareTmpDir prepares the temporary directory for file uploads
func PrepareTmpDir() (string, error) {
	executablePath, err := os.Executable() // create store dir base workdir
	if err != nil {
		return "", fmt.Errorf("failed to get executable path: %w", err)
	}

	fmt.Println("Current executable path:", executablePath)
	tmpDir := filepath.Join(filepath.Dir(executablePath), "tmp")
	fmt.Println("Current tmp dir path:", tmpDir)

	if err := CheckAndCreateDir(tmpDir); err != nil {
		return "", err
	}

	return tmpDir, nil
}

// SafeFileName returns a safe filename by extracting the base name
func SafeFileName(filename string) string {
	return filepath.Base(filename)
}
