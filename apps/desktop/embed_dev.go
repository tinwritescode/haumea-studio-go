//go:build !production

package desktopassets

import (
	"io/fs"
	"os"
)

// Assets serves the built frontend directory during development and testing.
func Assets() fs.FS {
	return os.DirFS("apps/desktop/dist")
}
