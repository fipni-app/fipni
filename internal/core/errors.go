package core

import (
	"errors"
	"slices"

	"github.com/fipni-app/fipni/internal/store"
)

// CodeInternal is the code for an unexpected error. Its details are logged and
// never sent to the caller.
const CodeInternal = "internal"

// ErrorCode gives each expected error a short code. REST and MCP both use it,
// so they describe a refusal the same way. There is a message called
// "error_<code>" for every code.
func ErrorCode(err error) string {
	for _, known := range knownErrors {
		if errors.Is(err, known.err) {
			return known.code
		}
	}
	return CodeInternal
}

// knownErrors are checked in order: the first that matches gives the code.
var knownErrors = []struct {
	err  error
	code string
}{
	{ErrInvalid, "invalid"},
	{ErrNoRight, "no_right"},
	{ErrSecretLike, "secret_like"},
	{ErrForbidden, "forbidden"},
	{ErrApprovalNeeded, "approval_needed"},
	{ErrStopped, "stopped"},
	{ErrPaused, "paused"},
	{store.ErrNotApproved, "not_approved"},
	{store.ErrTooManyWaiting, "too_many_waiting"},
	{store.ErrNoSuchApproval, "not_found"},
	{store.ErrBadInvite, "bad_invite"},
	{store.ErrInvalidPath, "invalid_path"},
	{store.ErrInvalidTag, "invalid_tag"},
	{store.ErrNotFound, "not_found"},
	{store.ErrExists, "exists"},
	{store.ErrRevision, "revision_conflict"},
	{store.ErrBlocked, "blocked"},
	{store.ErrOutsideChange, "outside_change"},
	{ErrSecretsNotSetUp, "secrets_not_set_up"},
	{ErrSecretsLocked, "secrets_locked"},
	{ErrNotTheRecoveryKey, "not_the_recovery_key"},
	{store.ErrNoSuchSecret, "not_found"},
	{store.ErrSecretExists, "exists"},
	{store.ErrSecretChanged, "secret_changed"},
	{store.ErrNoSuchTodo, "not_found"},
	{store.ErrNoSuchTemplate, "not_found"},
	{store.ErrRulesChanged, "rules_changed"},
	{store.ErrTodoChanged, "todo_changed"},
	{store.ErrTooManyTodos, "too_many_todos"},
}

// ErrorCodes lists every code ErrorCode can give besides CodeInternal, once
// each, so the doors can check they describe them all.
func ErrorCodes() []string {
	var out []string
	for _, known := range knownErrors {
		if !slices.Contains(out, known.code) {
			out = append(out, known.code)
		}
	}
	return out
}
