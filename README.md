# FSrv - Simple File Server

A simple HTTP file server written in Go that allows you to upload, download, list, and delete files through a web interface.

## Features

- 📤 Upload files via web interface or curl
- 📥 Download files with a single click
- 📋 List all files with size and modification time
- 🗑️ Delete files (optional)
- 🗂️ Namespaces to keep different users' files apart
- 📊 Human-readable file sizes
- 🔒 Safe filename handling
- 💾 Support for large file uploads (configurable)
- 🎯 Proper HTTP status codes for both browser and curl users

## Project Structure

```
fsrv/
├── cmd/
│   └── fsrv/
│       └── main.go              # Main application entry point
├── internal/
│   ├── config/                  # Configuration management
│   │   ├── config.go
│   │   └── config_test.go
│   ├── handler/                 # HTTP request handlers
│   │   ├── handler.go
│   │   └── handler_test.go
│   ├── service/                 # Business logic layer
│   │   ├── errors.go
│   │   ├── service.go
│   │   └── service_test.go
│   └── util/                    # Utility functions
│       ├── util.go
│       └── util_test.go
├── web/
│   ├── templates/               # HTML templates
│   │   ├── files.html
│   │   ├── info.html
│   │   └── upload.html
│   └── fs.go                    # Embedded filesystem
├── Makefile
├── go.mod
├── README.md
├── LICENSE
└── .gitignore
```

## Installation

### Build from source

```bash
# Clone the repository
git clone https://github.com/zxpbenson/fsrv.git
cd fsrv

# Build using Makefile
make build

# Run the application
./build/fsrv
```

### Manual Build

```bash
go build -o build/fsrv ./cmd/fsrv
```

### Using go install

```bash
go install github.com/zxpbenson/fsrv/cmd/fsrv@latest
```

## Usage

### Command Line Options

```bash
./fsrv [options]
```

Options:
- `-p <port>`: Specify the port to listen on (default: 8080)
- `-d`: Enable file deletion (default: false). Without it `DELETE /del` returns 403 and the UI hides the button
- `-s <directory>`: Specify the directory to store files (default: ./store)
- `-n <hostname>`: Specify the server name (default: system hostname)
- `-m <size>`: Max file size to upload, as a power of 2 (default: 32, which means 1<<32 = 4GB). Must be in 0..62

### Examples

Start server on port 8080:
```bash
./fsrv
```

Start server on port 3000 with delete enabled:
```bash
./fsrv -p 3000 -d
```

Start server with custom store directory:
```bash
./fsrv -s /path/to/store
```

Start server with max file size of 8GB:
```bash
./fsrv -m 33
```

### Temporary directory

Large multipart uploads are buffered on disk before being moved into the store.
Because the system `/tmp` is often too small for that, FSrv creates a `tmp/`
directory **next to the executable** at startup and points `TMPDIR` at it. The
directory containing the binary must therefore be writable, and needs enough
free space for the largest upload you expect.

## API Endpoints

Every endpoint accepts an optional `ns` parameter; see [Namespaces](#namespaces).

- `GET /` or `GET /files`: List all files
- `GET /toUpload`: Show upload page
- `POST /upload`: Upload a file
- `GET /download?file=<filename>`: Download a file
- `DELETE /del?file=<filename>`: Delete a file (requires `-d`, otherwise 403)

### HTTP Status Codes

FSrv is designed to serve both **browser users** (who see HTML pages) and **curl/script users** (who rely on HTTP status codes to determine success or failure). All endpoints return proper HTTP status codes:

| Status Code | Meaning | Example |
|-------------|---------|---------|
| 200 | Success | File uploaded/downloaded/deleted/listed successfully |
| 400 | Bad Request | Upload without a `file` field, download/delete of a directory, or a malformed `ns` |
| 403 | Forbidden | Tried to delete while the server runs without `-d` |
| 404 | Not Found | File does not exist |
| 405 | Method Not Allowed | Wrong method for the endpoint; the response carries an `Allow` header, e.g. `Allow: DELETE` |
| 409 | Conflict | Uploaded a file that already exists |
| 413 | Request Entity Too Large | File exceeds the configured max size |
| 500 | Internal Server Error | Server-side I/O failure |

This makes it easy for curl users to check results programmatically:

```bash
# Upload and check status
HTTP_CODE=$(curl -s -o /dev/null -w '%{http_code}' -F 'file=@test.txt' http://localhost:8080/upload)
if [ "$HTTP_CODE" -eq 200 ]; then
  echo "Upload succeeded"
elif [ "$HTTP_CODE" -eq 409 ]; then
  echo "File already exists"
fi

# Download with error handling
curl -f -o 'file.txt' 'http://localhost:8080/download?file=file.txt' || echo "Download failed"
```

## Upload Files

### Via Web Interface

1. Open `http://localhost:8080/toUpload` in your browser
2. In **Namespace**, pick an existing namespace from the suggestions or type a new
   name (a new namespace is created on its first upload). `default` is always
   offered and pre-filled, even when the store is empty
3. Select a file and click "Start Upload"

### Via curl

```bash
curl -F 'file=@/path/to/file' http://localhost:8080/upload
```

## Download Files

### Via Web Interface

1. Open `http://localhost:8080/files` in your browser
2. Click on the file you want to download

### Via curl

```bash
curl -L -o 'filename' 'http://localhost:8080/download?file=filename'
```

## Delete Files

### Via Web Interface

1. Open `http://localhost:8080/files` in your browser
2. Click the "Delete" button next to the file (if delete is enabled)

### Via curl

```bash
curl -X DELETE 'http://localhost:8080/del?file=filename'
```

> **Breaking change:** deletion used to be `GET /del`. It is now `DELETE`, so that
> a prefetch, a crawler or a pasted link can no longer remove a file. A plain
> `GET /del` now returns `405` with `Allow: DELETE`. Deletion also requires the
> server to be started with `-d`, otherwise every attempt returns `403`.

## Namespaces

Namespaces keep different users' files in separate directories. Every endpoint
accepts an optional `ns` parameter; omitting it selects the default namespace.

```bash
# Default namespace (these two are equivalent, and need no changes from pre-namespace scripts)
curl -F 'file=@/path/to/file' 'http://localhost:8080/upload'
curl -F 'file=@/path/to/file' 'http://localhost:8080/upload?ns=default'

# Someone else's namespace
curl -F 'file=@/path/to/file' 'http://localhost:8080/upload?ns=teamA'
curl   'http://localhost:8080/files?ns=teamA'
curl -L -o 'file' 'http://localhost:8080/download?file=file&ns=teamA'
curl -X DELETE 'http://localhost:8080/del?file=file&ns=teamA'
```

In the web interface, the file list page has a namespace selector listing
every namespace on the server, sorted by name. Opening `/` or `/files` without
`ns` shows the first namespace in that order; this applies to the listing page
only, and every API endpoint still treats a missing `ns` as `default`. A new
namespace is created by uploading into it, either by typing its name on the
upload page or with curl.

For uploads the namespace can also be sent as a form field, which is what the
upload page does. An explicit `?ns=` in the URL takes precedence over the field:

```bash
curl -F 'ns=teamA' -F 'file=@/path/to/file' 'http://localhost:8080/upload'
```

Files are stored under `<store>/<namespace>/`. `default` is reserved: it cannot
be claimed as a user namespace, and passing `?ns=default` explicitly is the same
as omitting the parameter.

Namespace names:

- are lowercased, so `teamA` and `TeamA` are the same namespace
- may contain ASCII letters, digits, `.`, `_` and `-`, up to 64 characters
- may not be `.` or `..`, contain path separators, or be a Windows device name
  such as `con` or `nul`
- anything else is rejected with `400`, never silently redirected to `default`,
  so a typo cannot quietly write into the shared area

> **Namespaces are isolation, not access control.** Anyone who can reach the port
> can read or write any namespace by naming it, and the selector shows every
> namespace name. Use namespaces to stop files from colliding, not to keep out
> users who should be denied.

### Migrating an existing store

Files written by older versions sit directly in the store root, outside any
namespace, so they will not appear after this change. Move them in once:

```bash
cd store
mkdir -p default
# Move every regular file that is not a namespace directory into default/
find . -maxdepth 1 -type f -exec mv -n {} default/ \;
```

## Development

This project includes a `Makefile` to simplify common development tasks.

### Running tests

```bash
make test

# Run tests with coverage report
make test-coverage
```

### Code Quality

```bash
# Format code
make fmt

# Run linter
make lint

# Run vet
make vet
```

### Building

```bash
make build
```

### Running

```bash
# Build and run
make run

# Or run directly from build
./build/fsrv
```

### Cleaning

```bash
make clean
```

> **Warning:** besides build artifacts, `make clean` runs `rm -rf store tmp` in
> the project directory. If you started the server from the project directory
> with the default `-s ./store`, this **deletes every uploaded file in every
> namespace**. Back up or move `store/` first, or start the server with `-s`
> pointing elsewhere.

### Cross Compilation

```bash
# Build all platforms (Linux/Windows/macOS)
make cross-compile

# Build for a specific platform
make cross-compile GOOS=linux GOARCH=arm64
make cross-compile GOOS=windows GOARCH=amd64
```

## Architecture

The application follows a clean architecture pattern:

- **Config Layer**: Handles configuration parsing and management
- **Service Layer**: Contains business logic for file operations
- **Handler Layer**: Handles HTTP requests and responses
- **Util Layer**: Provides utility functions for common operations

## License

MIT License. See [LICENSE](LICENSE).

## Contributing

Contributions are welcome! Please feel free to submit a Pull Request.
