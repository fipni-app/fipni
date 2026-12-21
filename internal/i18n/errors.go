package i18n

import "strings"

// Error is an error a person may read, kept as a message key and the values
// for its blanks rather than as finished text, so that it can be shown in the
// person's language when it reaches them (Printer.Error). A value that is
// itself an error is shown in the same language, and is wrapped: errors.Is
// still finds it.
//
// Error() is the English text. Logs and the "detail" that agents get stay in
// English, exactly as before these errors were translated.
type Error struct {
	key  string
	args []any
}

// Err makes an Error from the message called key, with args for its blanks.
// In the message files, a blank for an error is written %v.
func Err(key string, args ...any) error {
	return &Error{key: key, args: args}
}

func (e *Error) Error() string { return New(English).Error(e) }

// Unwrap gives the errors among the values, for errors.Is and errors.As.
func (e *Error) Unwrap() []error {
	var wrapped []error
	for _, a := range e.args {
		if err, ok := a.(error); ok {
			wrapped = append(wrapped, err)
		}
	}
	return wrapped
}

// Error returns err's text in this language. An Error is shown in this
// language, with the errors it holds; errors joined with errors.Join are
// shown each in turn. Other errors, such as the operating system's, are shown
// as they are.
func (p Printer) Error(err error) string {
	if err == nil {
		return ""
	}
	if e, ok := err.(*Error); ok {
		args := make([]any, len(e.args))
		for i, a := range e.args {
			if inner, ok := a.(error); ok {
				a = p.Error(inner)
			}
			args[i] = a
		}
		return p.T(e.key, args...)
	}
	// errors.Join's text is each error's text on its own line. Other errors
	// that hold several (fmt.Errorf with two %w) have text of their own.
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		parts := joined.Unwrap()
		english := make([]string, len(parts))
		shown := make([]string, len(parts))
		for i, part := range parts {
			english[i] = part.Error()
			shown[i] = p.Error(part)
		}
		if strings.Join(english, "\n") == err.Error() {
			return strings.Join(shown, "\n")
		}
	}
	return err.Error()
}
