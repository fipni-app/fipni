// Package i18n holds the text Fipni shows to people, in English and Spanish.
// ("i18n" is the usual short name for "internationalization".)
package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"
)

// The line below copies the message files into the program when it is built, so
// Fipni stays a single file.
//
//go:embed messages/*.json
var files embed.FS

// Supported languages.
const (
	English = "en"
	Spanish = "es"
)

// catalogs maps a language to its messages. A broken message file stops the
// program at startup; the tests catch that before it can ship.
var catalogs = map[string]map[string]string{
	English: load(English),
	Spanish: load(Spanish),
}

func load(lang string) map[string]string {
	data, err := files.ReadFile("messages/" + lang + ".json")
	if err != nil {
		panic(err)
	}
	var messages map[string]string
	if err := json.Unmarshal(data, &messages); err != nil {
		panic(fmt.Sprintf("messages/%s.json: %v", lang, err))
	}
	return messages
}

// Detect picks the language. FIPNI_LANG wins; otherwise the usual system
// settings are used, in their standard order. Anything not Spanish is English.
func Detect(getenv func(string) string) string {
	for _, key := range []string{"FIPNI_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		value := strings.ToLower(getenv(key))
		if value == "" {
			continue
		}
		// Values look like "es", "es_ES.UTF-8" or "es-MX".
		code, _, _ := strings.Cut(value, ".")
		code, _, _ = strings.Cut(code, "_")
		code, _, _ = strings.Cut(code, "-")
		if code == Spanish {
			return Spanish
		}
		return English
	}
	return English
}

// Printer returns messages in one language.
type Printer struct {
	lang string
}

// New returns a Printer. An unsupported language gets English.
func New(lang string) Printer {
	if _, ok := catalogs[lang]; !ok {
		lang = English
	}
	return Printer{lang: lang}
}

// Lang is the language this Printer uses, such as "en".
func (p Printer) Lang() string { return p.lang }

// Pick is the name of a message in the words of one system, such as "_windows", where
// there is one with such an ending, and the name itself otherwise. Words can be for a part
// of a system: with "_windows_task", those that end in "_windows" are the next best.
func (p Printer) Pick(key, words string) string {
	for words != "" {
		if _, ok := catalogs[p.lang][key+words]; ok {
			return key + words
		}
		words = words[:max(0, strings.LastIndex(words, "_"))]
	}
	return key
}

// T returns the message called key, with args filled into its blanks. An
// unknown key is returned as it is, which is easy to spot.
func (p Printer) T(key string, args ...any) string {
	message, ok := catalogs[p.lang][key]
	if !ok {
		return key
	}
	if len(args) == 0 {
		return message
	}
	return fmt.Sprintf(message, args...)
}
