package service

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// This is Fipni as one person on Windows. A service there needs an administrator, who would
// have to be told the person's password. So it is a task: an entry in the list of Windows'
// Task Scheduler, which starts a program when the person logs in. A person may put one for
// themselves there without an administrator, as long as it is for nobody else.
//
// How a task is installed, upgraded and removed is in installer.go and scm.go, as for the
// service. Here is what a task says, and how that is written and read. It is built on every
// system, so that its tests run there too; how Windows is asked is in task_windows.go.
//
// A task gives a program less than the service does, and Fipni makes up for it (run_windows.go):
//   - no variables, so they are in the command line
//   - no file for its messages, so Fipni opens it
//   - no wish to stop: Windows would end Fipni at once. So "fipni service" tells it.

// taskWord is what the program is told in a task, where a person types "serve". It is in the
// tasks that are there, so it can never be another one.
const taskWord = "as-task"

const (
	taskWords = windowsWords + "_task"
	taskName  = "Fipni-" // and the person's number: two people on one computer have one each

	// everyMinute has Windows start Fipni again after it stopped. It does nothing while Fipni
	// runs. A task has a setting for this too, but that is about a task that could not be
	// started, not about a program that ended with an error.
	everyMinute = "PT1M"
)

// newTask is a person's own. user is their number, the way Windows writes it (S-1-5-21-...),
// and end ends a Fipni that does not stop by itself.
func newTask(at *base, list serviceList, user string, end func(pid int) error) *installer {
	at.aside = filepath.Dir(at.Log)
	is := kind{user: user, word: taskWord, restart: everyMinute, end: end}
	// What else the task says is read from what Fipni writes, so that the two are the same.
	e, _ := taskEntry(taskText(entry{User: user, Restart: everyMinute}), func(user string) string { return user })
	is.other = e.Other
	return inList(at, list, is)
}

// localOf is a person's folder for what programs keep on this computer alone. told is what
// Windows says, made out of the variable that names the home folder. When that one names
// another folder than the person's, so does what was told, and the usual place counts.
func localOf(home, variable, told string) string {
	if told == "" || !strings.EqualFold(variable, home) {
		return filepath.Join(home, "AppData", "Local")
	}
	return told
}

// windowsMine are the places of a person's own: below their folder for what programs keep on
// this computer alone, and their home folder.
func windowsMine(local, home, user string) Places {
	program := filepath.Join(local, "Programs", windowsFolder, windowsProgram)
	log := filepath.Join(local, windowsFolder, "fipni.log")
	return Places{Program: program, File: taskName + user, Data: filepath.Join(home, ".fipni"), Log: log, Top: filepath.Dir(program), Commands: Commands{
		Messages: "Get-Content " + PowerShell(log) + " -Tail 50 -Encoding UTF8",
		TurnOn:   "& " + PowerShell(program) + " service install --just-me",
		Firewall: `netsh advfirewall firewall add rule name="Fipni" dir=in action=allow program=` + PowerShell(program) + ` protocol=TCP localport=`,
		Words:    taskWords,
		Stays:    true,
	}}
}

// PowerShell is a text as one word for Windows' shell, which takes four signs for the same
// quote.
func PowerShell(text string) string {
	return "'" + strings.NewReplacer("'", "''", "‘", "‘‘", "’", "’’", "‚", "‚‚", "‛", "‛‛").Replace(text) + "'"
}

// taskText is a task as Windows takes it.
//
// Both triggers are needed. The first starts Fipni at once when the person logs in, and names
// them: Windows lets nobody but an administrator make one for whoever logs in. The second
// starts it again after an error, also before the next login.
//
// The settings turn off what Windows does to a task unless it is told otherwise: it is
// not started or it is stopped while a laptop runs on its battery, it is stopped after three
// days, and it runs slowly, behind everything else.
func taskText(e entry) string {
	program, args := cutCommand(e.Command)
	in := func(text string) string {
		var b bytes.Buffer
		_ = xml.EscapeText(&b, []byte(text)) // writing to a buffer does not fail
		return b.String()
	}
	return `<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>Memory, wiki and guide for AI agents. https://github.com/fipni-app/fipni</Description>
  </RegistrationInfo>
  <Triggers>
    <LogonTrigger>
      <UserId>` + in(e.User) + `</UserId>
    </LogonTrigger>
    <TimeTrigger>
      <StartBoundary>2026-01-01T00:00:00</StartBoundary>
      <Repetition>
        <Interval>` + in(e.Restart) + `</Interval>
      </Repetition>
    </TimeTrigger>
  </Triggers>
  <Principals>
    <Principal id="Person">
      <UserId>` + in(e.User) + `</UserId>
      <LogonType>InteractiveToken</LogonType>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <Priority>5</Priority>
  </Settings>
  <Actions Context="Person">
    <Exec>
      <Command>` + in(program) + `</Command>
      <Arguments>` + in(strings.TrimSpace(args+" "+taskSet(e.Set))) + `</Arguments>
    </Exec>
  </Actions>
</Task>
`
}

// cutCommand parts a command into the program, in quotes, and what it is told.
func cutCommand(command string) (program, args string) {
	if rest, ok := strings.CutPrefix(command, `"`); ok {
		if end := strings.Index(rest, `"`); end >= 0 {
			return command[:end+2], strings.TrimSpace(rest[end+1:])
		}
	}
	return command, ""
}

// taskSet are variables as they go into a command line: each in quotes. Before a quote,
// Windows takes two "\" for one, and the name of a folder may end in one.
func taskSet(set []string) string {
	var words []string
	for _, one := range set {
		more := one[len(strings.TrimRight(one, `\`)):]
		words = append(words, `"`+one+more+`"`)
	}
	return strings.Join(words, " ")
}

var quoted = regexp.MustCompile(` "([^"]*)"`)

// taskGets is the way back from a command line: the word and the variables. ok is false when
// it says anything else, or says it in another way.
func taskGets(args string) (word string, set []string, ok bool) {
	word, _, _ = strings.Cut(args, " ")
	for _, found := range quoted.FindAllStringSubmatch(args[len(word):], -1) {
		one := strings.TrimRight(found[1], `\`)
		set = append(set, one+found[1][len(one):][(len(found[1])-len(one))/2:])
	}
	return word, set, strings.TrimSpace(word+" "+taskSet(set)) == args
}

// usual is what a task is when it does not say so, and what Windows may add by itself. The
// names and values are those of Microsoft's description of a task.
var usual = map[string]string{
	"Settings/AllowStartOnDemand":              "true",
	"Settings/AllowHardTerminate":              "true",
	"Settings/MultipleInstancesPolicy":         "IgnoreNew",
	"Settings/DisallowStartIfOnBatteries":      "true",
	"Settings/StopIfGoingOnBatteries":          "true",
	"Settings/StartWhenAvailable":              "false",
	"Settings/RunOnlyIfNetworkAvailable":       "false",
	"Settings/WakeToRun":                       "false",
	"Settings/Hidden":                          "false",
	"Settings/DeleteExpiredTaskAfter":          "PT0S",
	"Settings/Priority":                        "7",
	"Settings/RunOnlyIfIdle":                   "false",
	"Settings/UseUnifiedSchedulingEngine":      "false",
	"Settings/DisallowStartOnRemoteAppSession": "false",
	"Principals/Principal/RunLevel":            "LeastPrivilege",

	"Triggers/LogonTrigger/Enabled":                     "true",
	"Triggers/TimeTrigger/Enabled":                      "true",
	"Triggers/TimeTrigger/Repetition/StopAtDurationEnd": "false",
}

// taskEntry reads a task. number gives the number of a user whom it names in either of
// Windows' two ways, by number or by name.
func taskEntry(text string, number func(user string) string) (entry, error) {
	e := entry{starts: withComputer, Restart: never}
	var program, args []string
	var path []string
	var value strings.Builder
	leaf, on := false, 0 // on counts the triggers that are not turned off
	d := xml.NewDecoder(strings.NewReader(text))
	// It says that it is UTF-16, which it was before Windows' text became one of Go's.
	d.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	for {
		token, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return entry{}, err
		}
		switch token := token.(type) {
		case xml.StartElement:
			path = append(path, token.Name.Local)
			value.Reset()
			leaf = true
			if len(path) == 3 && (path[1] == "Triggers" || path[1] == "Actions") {
				e.Other = append(e.Other, path[1]+"="+path[2])
				if path[1] == "Triggers" {
					on++
				}
			}
		case xml.CharData:
			value.Write(token)
		case xml.EndElement:
			name, is := strings.Join(path[1:], "/"), strings.Join(strings.Fields(value.String()), " ")
			path = path[:len(path)-1]
			if !leaf {
				continue // it only holds others
			}
			leaf = false
			if strings.HasPrefix(name, "Triggers/") && strings.Count(name, "/") == 2 && strings.HasSuffix(name, "/Enabled") && is == "false" {
				on--
			}
			switch {
			case strings.HasPrefix(name, "RegistrationInfo/"), strings.HasPrefix(name, "Settings/IdleSettings/"):
				// Who made it, and what matters only with RunOnlyIfIdle.
			case usual[name] == is && is != "":
			case name == "Settings/Enabled":
				if is != "true" {
					e.starts = turnedOff
				}
			case name == "Principals/Principal/UserId" && e.User == "":
				e.User = number(is)
			case name == "Triggers/TimeTrigger/Repetition/Interval" && e.Restart == never:
				e.Restart = is
			case name == "Actions/Exec/Command":
				program = append(program, value.String())
			case name == "Actions/Exec/Arguments":
				args = append(args, value.String())
			case strings.HasPrefix(name, "Triggers/") && strings.HasSuffix(name, "/UserId"):
				e.Other = append(e.Other, name+"="+number(is))
			case strings.Count(name, "/") > 0:
				e.Other = append(e.Other, name+"="+is)
			}
		}
	}
	if on == 0 && e.starts == withComputer {
		e.starts = byItself
	}
	slices.Sort(e.Other)
	// The spaces in a path count, so these two are as they were written.
	e.Command = `"` + strings.Trim(strings.Join(program, " & "), `"`) + `"`
	said := strings.Join(args, " & ")
	if word, set, ok := taskGets(said); ok {
		said, e.Set = word, set
	}
	if said != "" {
		e.Command += " " + said
	}
	return e, nil
}
