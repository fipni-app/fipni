// Package logo holds Fipni's logo and the pictures of the tray's icon that are made from it.
// They are built into the tray, so it stays one file. The logo is exchanged in this folder
// and nowhere else: README.md here says how.
package logo

import "embed"

//go:embed on.png off.png stopped.png on.ico off.ico stopped.ico
var files embed.FS

// The pictures there are, one for each way Fipni can be.
const (
	On      = "on"
	Off     = "off"
	Stopped = "stopped" // by itself
)

// PNG returns a picture as a PNG, for Linux.
func PNG(name string) []byte { return file(name + ".png") }

// ICO returns a picture as an ICO, which holds it in several sizes, for Windows.
func ICO(name string) []byte { return file(name + ".ico") }

// file returns nothing for a picture that there is not. A test looks at every one there is.
func file(name string) []byte {
	b, _ := files.ReadFile(name)
	return b
}
