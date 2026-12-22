package settings

// Kind is how a setting is typed on the Settings page.
type Kind string

// The kinds of setting.
const (
	Number Kind = "number"
	YesNo  Kind = "yesno"  // "yes" or "no"
	Choice Kind = "choice" // one of Choices
	Text   Kind = "text"
	List   Kind = "list" // several, with commas between them
)

// Field is one setting of config.json, as the Settings page shows it. Its label
// and its help are the messages "setting_<name>" and "setting_<name>_help".
type Field struct {
	Name    string
	Section string // the part of the page it is in: the message "web_settings_<section>"
	Kind    Kind
	Choices []string // for Choice: each is the message "setting_<name>_<choice>"
	// ReadOnly: shown, never changed here. Its help says why.
	ReadOnly bool
	// Password: changing it asks for the web password. It is about safety,
	// about where page text goes, or can lose something.
	Password bool
}

// Fields are all of the settings, in the order of the page. A test checks that
// none in config.Config is missing here, so a new one cannot be forgotten.
var Fields = []Field{
	{Name: "depth_warning", Section: "pages", Kind: Number},
	{Name: "source_max_age_days", Section: "pages", Kind: Number},
	{Name: "todo_stale_days", Section: "pages", Kind: Number},

	{Name: "approval_for", Section: "safety", Kind: Choice, Password: true,
		Choices: []string{"others_pages", "all_changes", "nothing"}},
	{Name: "agents_may_stop", Section: "safety", Kind: YesNo, Password: true},
	{Name: "brake_window", Section: "safety", Kind: Text, Password: true},
	{Name: "brake_changes", Section: "safety", Kind: Number, Password: true},

	{Name: "backup_every", Section: "backups", Kind: Text, Password: true},
	{Name: "backup_keep", Section: "backups", Kind: Number, Password: true},
	{Name: "backup_dir", Section: "backups", Kind: Text, ReadOnly: true},

	{Name: "ai_url", Section: "ai", Kind: Text, Password: true},
	{Name: "ai_model", Section: "ai", Kind: Text, Password: true},

	{Name: "trusted_proxies", Section: "login", Kind: List, Password: true},

	{Name: "listen", Section: "network", Kind: Text, ReadOnly: true},
	{Name: "network_listen", Section: "network", Kind: Text, ReadOnly: true},
	{Name: "network_names", Section: "network", Kind: List, ReadOnly: true},
}

func field(name string) (Field, bool) {
	for _, f := range Fields {
		if f.Name == name {
			return f, true
		}
	}
	return Field{}, false
}
