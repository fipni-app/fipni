package cli

import (
	"bufio"
	"io"
	"strings"
)

// mark is a byte order mark: three bytes (EF BB BF) that nobody sees. Windows' own PowerShell
// (5.1) puts it in front of what it pipes to a program, when its window speaks UTF-8. The
// person never typed it, so all that comes in on standard input is read here, without it.
const mark = "\ufeff"

// maxLine is the most read of one line.
const maxLine = 4 << 10

// typedLine reads one line from standard input, with its line end, as ReadString does.
func (e env) typedLine() (string, error) {
	line, err := bufio.NewReader(io.LimitReader(e.stdin, maxLine)).ReadString('\n')
	return strings.TrimPrefix(line, mark), err
}

// typedText reads all of standard input. Of a text longer than most it gives back more than
// most, never just the part that fits, so that whoever checks its size refuses it.
func (e env) typedText(most int) (string, error) {
	data, err := io.ReadAll(io.LimitReader(e.stdin, int64(most+len(mark)+1)))
	return strings.TrimPrefix(string(data), mark), err
}
