# util

A collection of Go utility functions for common tasks.

## Features

- **Environment**: Helper functions for looking up environment variables with default values and type conversion (bool,
  int, URL, float64, duration).
- **File**: Secure file operations, atomic file writes, path expansion, and structured data loading/saving (JSON,
  YAML).
- **String**: String template expansion, sensitive string masking, and utilities like truncation and slice checking.
- **Wait**: Flexible waiting mechanisms for conditions, files, and function returns.

## Installation

```bash
go get github.com/dioad/util
```

## Usage

### Environment Variables

```go
import "github.com/dioad/util"

// Get with default
port := util.LookupEnvWithDefault("PORT", "8080")

// Get as boolean
debug, err := util.LookupEnvBool("DEBUG")

// Get as integer
timeout, err := util.LookupEnvInt("TIMEOUT")
```

### File Operations

```go
import "github.com/dioad/util"

// Safely open a file with path expansion (~, $ENV)
file, err := util.CleanOpen("~/config.json")

// Load a struct from JSON or YAML
type Config struct {
    Name string `json:"name"`
}
config, err := util.LoadStructFromFile[Config]("config.json")

// Save it again; a failed save leaves the existing file as it was
err = util.SaveStructToFile(config, "config.json")
```

### Atomic Writes

These write to a temporary file beside the target and rename it into place, so a failed write never leaves a truncated
file. Unlike the helpers above, they use paths as given and do not create directories.

```go
// Replace a file's contents
err := util.WriteFileAtomic("token", token, 0600)

// Stream from an encoder
err = util.WriteFileAtomicFunc("report.json", 0644, func(w io.Writer) error {
    return json.NewEncoder(w).Encode(report)
})

// Write several files, replacing none unless all were written
err = util.WriteFilesAtomic(0644,
    util.AtomicFile{Path: "manifest.json", Data: manifest},
    util.AtomicFile{Path: "manifest.json.sig", Data: signature},
)
```

### String Masking

```go
import "github.com/dioad/util"

// Create a masked string for sensitive data
apiKey := util.NewMaskedString("secret-api-key")
fmt.Println(apiKey) // Prints masked version
```

Masked strings also marshal masked, so logging a struct as JSON does not expose them. `SaveStructToFile` writes their
real values, and removes group and other permissions from the file when it does. To use your own encoder, pass it an
unmasked copy:

```go
data, err := json.Marshal(util.Unmasked(config))
```

Where possible, keep secrets out of configuration files and have the file name where to find them instead.

### Waiting

```go
import "github.com/dioad/util"

// Wait for a file to exist
err := util.WaitForFile(ctx, time.Second, 10, "ready.txt")
```

## License

Apache License 2.0. See [LICENSE](LICENSE) for details.
