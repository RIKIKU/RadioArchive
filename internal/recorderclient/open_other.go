//go:build !unix

package recorderclient

import "os"

// openNoFollow opens path for reading. The client runs on Linux; elsewhere
// only the type check after opening applies.
func openNoFollow(path string) (*os.File, error) { return os.Open(path) }
