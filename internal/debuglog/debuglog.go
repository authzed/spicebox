package debuglog

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
)

var (
	logger *log.Logger
	once   sync.Once
)

const logFileName = "spicebox-debug.log"

// Logger returns the shared file logger. The log file is created in the
// system temp directory (e.g. /tmp/spicebox-debug.log). Safe to call
// from any goroutine.
func Logger() *log.Logger {
	once.Do(func() {
		path := filepath.Join(os.TempDir(), logFileName)
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			// Fall back to stderr if we can't open the file.
			logger = log.New(os.Stderr, "[spicebox] ", log.LstdFlags)
			logger.Printf("WARNING: failed to open log file %s: %v", path, err)
			return
		}
		logger = log.New(f, "", log.LstdFlags|log.Lmicroseconds)
		logger.Printf("=== SpiceBox session started (log file: %s) ===", path)
	})
	return logger
}

// Printf is a convenience wrapper around Logger().Printf.
func Printf(format string, args ...interface{}) {
	Logger().Printf(format, args...)
}

// LogPath returns the path to the debug log file.
func LogPath() string {
	return filepath.Join(os.TempDir(), logFileName)
}

// LogRelationship logs a single relationship being written to SpiceDB.
func LogRelationship(resourceType, resourceID, relation, subjectType, subjectID, caveatName string, caveatContext map[string]string) {
	subject := fmt.Sprintf("%s:%s", subjectType, subjectID)
	if caveatName != "" {
		Printf("  REL: %s:%s#%s@%s [caveat=%s ctx=%v]",
			resourceType, resourceID, relation, subject, caveatName, caveatContext)
	} else {
		Printf("  REL: %s:%s#%s@%s",
			resourceType, resourceID, relation, subject)
	}
}

// LogCheck logs a SpiceDB permission check call and its result.
func LogCheck(label, resourceType, resourceID, permission string, caveatContext map[string]string, allowed bool, reason string) {
	Printf("  CHECK [%s]: %s:%s#%s caveat=%v => allowed=%v reason=%q",
		label, resourceType, resourceID, permission, caveatContext, allowed, reason)
}
