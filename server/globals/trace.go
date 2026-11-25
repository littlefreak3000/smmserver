package globals

import "os"

// Tracef logs a diagnostic line, but only when the server runs with SMM_TRACE=1 (in the environment or in data/settings.env).
// It is for finding out what the game asks the server (every request, every profile lookup), which fills the log in a normal
// session. The variable is read on each call, not once at start-up, because settings.env is loaded after this package is.
func Tracef(format string, a ...any) {
	if os.Getenv("SMM_TRACE") == "1" && Logger != nil {
		Logger.Infof(format, a...)
	}
}
