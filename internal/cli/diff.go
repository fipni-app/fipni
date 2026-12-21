package cli

import (
	"fmt"
	"strings"
	"unicode"
)

// visible makes text safe to show a person in a terminal. Control characters
// (other than tab), and invisible characters such as those that change the
// order text is displayed in, are shown as codes like \u202e. Text an agent
// wrote cannot then move the cursor, erase lines or reorder what the person
// sees, so what they approve is what they read.
func visible(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\t':
			b.WriteRune(r)
		case unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Co):
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// diffLine is one line of a comparison: ' ' kept, '-' removed, '+' added.
type diffLine struct {
	kind byte
	text string
}

// maxDiffCells limits the work a comparison may do (and its memory: four
// bytes a cell). Past it, the changed part is shown as all removed, then all
// added: still correct, only less tidy.
const maxDiffCells = 4_000_000

// diffLines compares two texts line by line.
func diffLines(before, after string) []diffLine {
	a, b := splitLines(before), splitLines(after)
	// Lines that are the same at the start and the end need no comparing.
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	endA, endB := len(a), len(b)
	for endA > start && endB > start && a[endA-1] == b[endB-1] {
		endA, endB = endA-1, endB-1
	}
	var out []diffLine
	for _, line := range a[:start] {
		out = append(out, diffLine{' ', line})
	}
	out = append(out, middle(a[start:endA], b[start:endB])...)
	for _, line := range a[endA:] {
		out = append(out, diffLine{' ', line})
	}
	return out
}

// splitLines splits text exactly: a final line break shows up as a last,
// empty line, so even a change to it is shown.
func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// middle compares the part that differs, keeping the longest run of lines the
// two have in common (the "longest common subsequence").
func middle(a, b []string) []diffLine {
	var out []diffLine
	if len(a)*len(b) > maxDiffCells {
		for _, line := range a {
			out = append(out, diffLine{'-', line})
		}
		for _, line := range b {
			out = append(out, diffLine{'+', line})
		}
		return out
	}
	// common[i][j] is how many lines a[i:] and b[j:] have in common.
	common := make([][]int32, len(a)+1)
	for i := range common {
		common[i] = make([]int32, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				common[i][j] = common[i+1][j+1] + 1
			} else {
				common[i][j] = max(common[i+1][j], common[i][j+1])
			}
		}
	}
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i] == b[j]:
			out = append(out, diffLine{' ', a[i]})
			i, j = i+1, j+1
		case common[i+1][j] >= common[i][j+1]:
			out = append(out, diffLine{'-', a[i]})
			i++
		default:
			out = append(out, diffLine{'+', b[j]})
			j++
		}
	}
	for ; i < len(a); i++ {
		out = append(out, diffLine{'-', a[i]})
	}
	for ; j < len(b); j++ {
		out = append(out, diffLine{'+', b[j]})
	}
	return out
}

// diffContext is how many unchanged lines are shown around each change.
const diffContext = 3

// printDiff shows a comparison, with long unchanged stretches folded away.
func (e env) printDiff(lines []diffLine) {
	show := func(l diffLine) { fmt.Fprintf(e.stdout, "    %c %s\n", l.kind, visible(l.text)) }
	for i := 0; i < len(lines); {
		if lines[i].kind != ' ' {
			show(lines[i])
			i++
			continue
		}
		j := i
		for j < len(lines) && lines[j].kind == ' ' {
			j++
		}
		keepStart, keepEnd := diffContext, diffContext
		if i == 0 {
			keepStart = 0
		}
		if j == len(lines) {
			keepEnd = 0
		}
		if j-i > keepStart+keepEnd+1 {
			for _, l := range lines[i : i+keepStart] {
				show(l)
			}
			e.say("show_unchanged", j-i-keepStart-keepEnd)
			for _, l := range lines[j-keepEnd : j] {
				show(l)
			}
		} else {
			for _, l := range lines[i:j] {
				show(l)
			}
		}
		i = j
	}
}
