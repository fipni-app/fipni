package service

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// one is a person, and the name that Windows knows them by as well.
const one, oneByName = "S-1-5-21-1-2-3-1001", `PC\one`

func numberOfOne(user string) string {
	if user == oneByName {
		return one
	}
	return user
}

func ownTask(t *testing.T) *installer {
	t.Helper()
	s := newTask(&base{Places: windowsMine("/local", "/home/one", one)}, nil, one, nil)
	return s
}

func asWindowsHasIt(t *testing.T, s *installer, change ...string) string {
	t.Helper()
	text := taskText(entryOf(s.text("en")))
	for i := 0; i < len(change); i += 2 {
		if !strings.Contains(text, change[i]) {
			t.Fatalf("no %q in\n%s", change[i], text)
		}
		text = strings.Replace(text, change[i], change[i+1], 1)
	}
	return text
}

func TestTaskPlaces(t *testing.T) {
	p := windowsMine("/local", "/home/one", one)
	if p.Own || p.Program != "/local/Programs/Fipni/fipni.exe" || p.Top != "/local/Programs/Fipni" || p.File != "Fipni-"+one || p.Home != "" || p.Data != "/home/one/.fipni" || p.Log != "/local/Fipni/fipni.log" || !p.Stays || p.Words != "_windows_task" {
		if filepath.Separator == '/' {
			t.Errorf("%+v", p)
		}
	}
	// A person's name can be in all of these, and Windows' shell reads a "$" in it.
	p = windowsMine("/it's $me", "/home", one)
	for what, c := range map[string][2]string{
		"messages": {p.Messages, `Get-Content '/it''s $me/Fipni/fipni.log' -Tail 50 -Encoding UTF8`},
		"turn on":  {p.TurnOn, `& '/it''s $me/Programs/Fipni/fipni.exe' service install --just-me`},
		"firewall": {p.Firewall, `netsh advfirewall firewall add rule name="Fipni" dir=in action=allow program='/it''s $me/Programs/Fipni/fipni.exe' protocol=TCP localport=`},
	} {
		if got := filepath.ToSlash(c[0]); got != c[1] {
			t.Errorf("%s: %s, want %s", what, got, c[1])
		}
	}
}

// What the task says is what decides whether Fipni runs as the person, and goes on running.
func TestTaskText(t *testing.T) {
	s := ownTask(t)
	text := asWindowsHasIt(t, s)
	for what, want := range map[string]string{
		"as nobody but the person":                "<UserId>" + one + "</UserId>\n      <LogonType>InteractiveToken</LogonType>",
		"without an administrator's rights":       "<RunLevel>LeastPrivilege</RunLevel>",
		"when this person logs in, and no other":  "<LogonTrigger>\n      <UserId>" + one + "</UserId>",
		"again within a minute":                   "<Interval>PT1M</Interval>",
		"not a second one next to it":             "<MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>",
		"for longer than three days":              "<ExecutionTimeLimit>PT0S</ExecutionTimeLimit>",
		"on a battery":                            "<DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>",
		"when the battery takes over":             "<StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>",
		"not behind everything else":              "<Priority>5</Priority>",
		"the program in quotes, as it has spaces": "<Command>&#34;" + s.Program + "&#34;</Command>",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("%s: no %s in\n%s", what, want, text)
		}
	}
	e, err := taskEntry(text, numberOfOne)
	if err != nil || e.String() != s.text("en") || e.starts != withComputer {
		t.Errorf("read again: %v\n%s\nwant\n%s", err, e, s.text("en"))
	}
}

// What Windows gives back is not letter for letter what it got, and that is no change of
// the person's. Everything else is.
func TestTaskChanged(t *testing.T) {
	s := ownTask(t)
	const settings = "  <Settings>\n"
	for _, c := range []struct {
		what    string
		text    string
		changed bool
		starts  uint32
	}{
		{"as it was written", asWindowsHasIt(t, s), false, withComputer},
		{"with what Windows says it is", `<?xml version="1.0" encoding="UTF-16"?>` + "\r\n" + strings.ReplaceAll(asWindowsHasIt(t, s), "\n", "\r\n"), false, withComputer},
		{"the person by name", asWindowsHasIt(t, s, one, oneByName, one, oneByName), false, withComputer},
		{"with what is usual", asWindowsHasIt(t, s, settings, settings+"<IdleSettings><StopOnIdleEnd>true</StopOnIdleEnd><RestartOnIdle>false</RestartOnIdle></IdleSettings><Enabled>true</Enabled><Hidden>false</Hidden><AllowStartOnDemand>true</AllowStartOnDemand><WakeToRun>false</WakeToRun>",
			"<LogonTrigger>", "<LogonTrigger><Enabled>true</Enabled>", "</Interval>", "</Interval><StopAtDurationEnd>false</StopAtDurationEnd>"), false, withComputer},
		{"without what is usual", asWindowsHasIt(t, s, "<RunLevel>LeastPrivilege</RunLevel>", "", "<MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>", ""), false, withComputer},
		{"in another order", asWindowsHasIt(t, s, "<Priority>5</Priority>", "", settings, settings+"<Priority>5</Priority>"), false, withComputer},
		{"who made it", asWindowsHasIt(t, s, "<RegistrationInfo>", "<RegistrationInfo><Author>PC\\one</Author><URI>\\Fipni</URI>"), false, withComputer},
		{"in Spanish, and with another folder", asWindowsHasIt(t, s, "LANG=en", "LANG=es", s.Data, "/else"), false, withComputer},
		{"turned off", asWindowsHasIt(t, s, settings, settings+"<Enabled>false</Enabled>"), false, turnedOff},

		{"both triggers turned off", asWindowsHasIt(t, s, "<LogonTrigger>", "<LogonTrigger><Enabled>false</Enabled>", "<TimeTrigger>", "<TimeTrigger><Enabled>false</Enabled>"), true, byItself},
		{"one trigger turned off", asWindowsHasIt(t, s, "<LogonTrigger>", "<LogonTrigger><Enabled>false</Enabled>"), true, withComputer},
		{"one trigger more", asWindowsHasIt(t, s, "<TimeTrigger>", "<BootTrigger><Enabled>true</Enabled></BootTrigger><TimeTrigger>"), true, withComputer},
		{"whoever logs in", asWindowsHasIt(t, s, "<UserId>"+one+"</UserId>", ""), true, withComputer},
		{"another person", asWindowsHasIt(t, s, one, "S-1-5-18", one, "S-1-5-18"), true, withComputer},
		{"with an administrator's rights", asWindowsHasIt(t, s, "LeastPrivilege", "HighestAvailable"), true, withComputer},
		{"not on a battery", asWindowsHasIt(t, s, "<DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>", ""), true, withComputer},
		{"only on an idle computer", asWindowsHasIt(t, s, settings, settings+"<RunOnlyIfIdle>true</RunOnlyIfIdle>"), true, withComputer},
		{"every five minutes", asWindowsHasIt(t, s, "PT1M", "PT5M"), true, withComputer},
		{"another program", asWindowsHasIt(t, s, "fipni.exe", "other.exe"), true, withComputer},
		{"a program more", asWindowsHasIt(t, s, "</Exec>", "</Exec><Exec><Command>other.exe</Command></Exec>"), true, withComputer},
		{"a variable more", asWindowsHasIt(t, s, "LANG=en&#34;", "LANG=en&#34; &#34;TZ=UTC&#34;"), true, withComputer},
		{"something else said to it", asWindowsHasIt(t, s, taskWord, taskWord+" --more"), true, withComputer},
		{"a folder to work in", asWindowsHasIt(t, s, "</Arguments>", "</Arguments><WorkingDirectory>/x</WorkingDirectory>"), true, withComputer},
	} {
		e, err := taskEntry(c.text, numberOfOne)
		if err != nil {
			t.Errorf("%s: %v", c.what, err)
			continue
		}
		// What is asked of an entry goes through its text.
		if got := s.changed(e.String()); got != c.changed || e.starts != c.starts {
			t.Errorf("%s: changed %v, starts %d:\n%s", c.what, got, e.starts, e)
		}
	}
	for _, broken := range []string{"<Task>", "<Task></Tusk>", "</Task>", "<Task><Settings>"} {
		if e, err := taskEntry(broken, numberOfOne); err == nil {
			t.Errorf("%s is read as\n%s", broken, e)
		}
	}
	if e, err := taskEntry("", numberOfOne); err != nil || e.Command != `""` || !s.changed(e.String()) {
		t.Errorf("nothing at all: %+v, %v", e, err)
	}
}

// A person who had the task started when nothing else does, and no more after an error.
func TestTaskWithoutTheMinute(t *testing.T) {
	s := ownTask(t)
	text := asWindowsHasIt(t, s)
	from, to := strings.Index(text, "    <TimeTrigger>"), strings.Index(text, "  </Triggers>")
	e, err := taskEntry(text[:from]+text[to:], numberOfOne)
	if err != nil || e.Restart != never || e.starts != withComputer || !s.changed(e.String()) {
		t.Errorf("%+v, %v", e, err)
	}
}

// A folder comes back from the command line as it went in, whatever it is called.
func TestTaskFolder(t *testing.T) {
	for _, folder := range []string{`C:\Users\one\.fipni`, `C:\my wiki`, `D:\`, `\\server\share\`, `C:\a=b & <c> 'd'`, `C:\日本\ñ`, `C:\two  spaces`} {
		set := []string{"FIPNI_DATA=" + folder, "FIPNI_LANG=es"}
		e, err := taskEntry(taskText(entry{Command: `"C:\x y\fipni.exe" as-task`, User: one, Restart: everyMinute, Set: set}), numberOfOne)
		if err != nil || e.Command != `"C:\x y\fipni.exe" as-task` || !slices.Equal(e.Set, set) {
			t.Errorf("%s: %+v, %v", folder, e, err)
		}
	}
	// What it holds is put there by Windows, so where it leads is not known.
	s := ownTask(t)
	for data, want := range map[string]string{"%USERPROFILE%/wiki": "", "/wiki/$(Arg0)": "", "wiki": "", s.Data: s.Data} {
		if filepath.Separator != '/' && data == s.Data {
			continue // "/home" has no drive there, so it is not named from the top
		}
		text := strings.Replace(s.text("en"), "DATA="+s.Data, "DATA="+data, 1)
		if got := s.folder(text); got != want {
			t.Errorf("%s leads to %q, want %q", data, got, want)
		}
	}
}

// The command line as Windows' own rules part it: a "\" counts double only before a quote.
func TestTaskSet(t *testing.T) {
	for _, c := range []struct {
		set  []string
		line string
	}{
		{nil, "as-task"},
		{[]string{`A=x`}, `as-task "A=x"`},
		{[]string{`A=D:\`, `B=c:\d e`}, `as-task "A=D:\\" "B=c:\d e"`},
		{[]string{`A=x\\`}, `as-task "A=x\\\\"`},
		{[]string{``}, `as-task ""`},
	} {
		if got := strings.TrimSpace("as-task " + taskSet(c.set)); got != c.line {
			t.Errorf("%q: %s, want %s", c.set, got, c.line)
		}
		if word, set, ok := taskGets(c.line); word != "as-task" || !slices.Equal(set, c.set) || !ok {
			t.Errorf("%s: %q, %q, %v", c.line, word, set, ok)
		}
	}
	for _, line := range []string{`as-task A=x`, `as-task "A=x`, `as-task  "A=x"`, `as-task "A=x"y`, `as-task "A=x\"`, `as-task "A=x" more`} {
		if word, set, ok := taskGets(line); ok {
			t.Errorf("%s is taken for %q, %q", line, word, set)
		}
	}
}

// Windows makes the second folder out of a variable, and that can be somebody else's.
func TestLocalOf(t *testing.T) {
	home := filepath.Join("C:", "Users", "me")
	usual, moved := filepath.Join(home, "AppData", "Local"), filepath.Join("D:", "me", "Local")
	for _, c := range []struct{ variable, told, want string }{
		{home, usual, usual},
		{strings.ToUpper(home), moved, moved}, // the person has moved it
		{home, "", usual},
		{filepath.Join("C:", "Users", "other"), filepath.Join("C:", "Users", "other", "AppData", "Local"), usual},
		{"", moved, usual},
	} {
		if got := localOf(home, c.variable, c.told); got != c.want {
			t.Errorf("USERPROFILE is %q, and Windows says %q: %q, want %q", c.variable, c.told, got, c.want)
		}
	}
}
