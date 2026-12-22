package cli

import (
	"io"
	"os"

	"github.com/fipni-app/fipni/internal/service"
)

// mostLog is how large the file with a service's messages may grow on a Mac. Fipni
// writes little, but one that cannot start tries again every 10 seconds, for as long
// as the network is away, and says why each time.
const mostLog = 1 << 20

// smallLog writes to that file, and empties it once it is larger. Linux has a
// journal that does so by itself. A Mac has nothing like it.
type smallLog struct{ file *os.File }

func (l smallLog) Write(text []byte) (int, error) {
	if info, err := l.file.Stat(); err == nil && info.Size() > mostLog && l.file.Truncate(0) == nil {
		_, _ = l.file.Seek(0, io.SeekStart) // where it is not written at its end anyway
	}
	return l.file.Write(text)
}

// keepSmall has the messages of this Fipni go through smallLog when launchd started it
// as the service: it gives that its name. Any other file somebody sends the messages
// to is theirs, and only grows.
func (e env) keepSmall() env {
	if e.getenv("XPC_SERVICE_NAME") != service.Label {
		return e
	}
	for _, to := range []*io.Writer{&e.stdout, &e.stderr} {
		if file, ok := (*to).(*os.File); ok {
			if info, err := file.Stat(); err == nil && info.Mode().IsRegular() {
				*to = smallLog{file}
			}
		}
	}
	return e
}
