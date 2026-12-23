package cli

import (
	"io"
	"io/fs"
	"os"
	"sync"

	"github.com/fipni-app/fipni/internal/service"
)

// mostLog is how large the file with a service's messages may grow, on a Mac and on
// Windows. Fipni writes little, but one that cannot start tries again every 10 seconds,
// for as long as the network is away, and says why each time.
const mostLog = 1 << 20

// smallLog writes to that file, and empties it once it is larger. Linux has a
// journal that does so by itself. A Mac and Windows have nothing like it.
//
// On Windows it needs a file that was opened without O_APPEND, as the service does
// (service.Main): with it, Windows refuses to empty the file, and it only grows.
type smallLog struct {
	turn sync.Mutex // one message at a time, from whichever part of Fipni
	file *os.File
}

func (l *smallLog) Write(text []byte) (int, error) {
	l.turn.Lock()
	defer l.turn.Unlock()
	if info, err := l.file.Stat(); err == nil && info.Size() > mostLog && l.file.Truncate(0) == nil {
		_, _ = l.file.Seek(0, io.SeekStart) // where it is not written at its end anyway
	}
	return l.file.Write(text)
}

// keepSmall has the messages of this Fipni go through smallLog when it is the service.
// Any other file somebody sends the messages to is theirs, and only grows.
//
// launchd opens the file twice, once for each kind of message, and each opening has a
// place of its own in it. Both kinds go through the first one: after the file was
// emptied, the other would go on writing far behind its new end.
func (e env) keepSmall() env {
	if !service.KeepsMessages(e.getenv) {
		return e
	}
	var log *smallLog
	var its fs.FileInfo
	for _, to := range []*io.Writer{&e.stdout, &e.stderr} {
		file, ok := (*to).(*os.File)
		if !ok {
			continue
		}
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if log == nil || !os.SameFile(its, info) {
			log, its = &smallLog{file: file}, info
		}
		*to = log
	}
	return e
}
