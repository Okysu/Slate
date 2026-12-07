package errors

import (
	"errors"
	"fmt"

	"github.com/git-slate/git-slate/core/i18n"
)

// Exit codes aligned with v1.4 specification.
const (
	ExitSuccess          = 0
	ExitConfigOrArgError = 2
	ExitHardCheckFailed  = 3
	ExitNetworkOrRemote  = 4
	ExitNoChanges        = 5
	ExitFailedBeforeSw   = 6
	ExitFailedRolledBack = 7
	ExitRollbackFailed   = 8
)

// Stable error codes shared by CLI and GUI.
const (
	CodeConfigInvalid      = "SLATE_CFG_001"
	CodeConfigNotFound     = "SLATE_CFG_002"
	CodeArgInvalid         = "SLATE_CFG_003"
	CodeEnvMissingTool     = "SLATE_ENV_101"
	CodeEnvNotGitRepo      = "SLATE_ENV_102"
	CodeHardWorktreeDirty  = "SLATE_CHK_201"
	CodeHardTagNotOnOrigin = "SLATE_CHK_202"
	CodeHardNoIdentity     = "SLATE_CHK_203"
	CodeHardUnsafeOption   = "SLATE_CHK_204"
	CodeHardInvalidParam   = "SLATE_CHK_205"
	CodeNetAllUnreachable  = "SLATE_NET_401"
	CodeNetAuthFailed      = "SLATE_NET_402"
	CodeNetUnreachable     = "SLATE_NET_403"
	CodeNetLockConflict    = "SLATE_NET_405"
	CodeNetRemoteFailed    = "SLATE_NET_406"
	CodeNoChanges          = "SLATE_NOOP_501"
	CodeDeployBeforeSwitch = "SLATE_DEP_601"
	CodeDeployRolledBack   = "SLATE_DEP_701"
	CodeDeployRollbackFail = "SLATE_DEP_801"
)

// SlateError is the canonical structured error returned across core/service, CLI, and GUI.
type SlateError struct {
	Code       string `json:"code"`
	MessageKey string `json:"message_key,omitempty"`
	Title      string `json:"title"`
	Message    string `json:"message"`
	Hint       string `json:"hint,omitempty"`
	ExitCode   int    `json:"exit_code"`
	Cause      error  `json:"-"`
}

func (e *SlateError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" && e.Message != e.Title {
		return fmt.Sprintf("%s: %s", e.Title, e.Message)
	}
	return e.Title
}

func (e *SlateError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// New constructs a new SlateError.
func New(code string, exitCode int, title, message, hint string, cause error) *SlateError {
	return &SlateError{
		Code:     code,
		Title:    title,
		Message:  message,
		Hint:     hint,
		ExitCode: exitCode,
		Cause:    cause,
	}
}

// NewT constructs a localized SlateError from an i18n key prefix (e.g. "error.lock_held").
func NewT(code string, exitCode int, keyPrefix string, params map[string]any, cause error) *SlateError {
	return &SlateError{
		Code:       code,
		MessageKey: keyPrefix + ".message",
		Title:      i18n.T(keyPrefix+".title", params),
		Message:    i18n.T(keyPrefix+".message", params),
		Hint:       i18n.T(keyPrefix+".hint", params),
		ExitCode:   exitCode,
		Cause:      cause,
	}
}

// As extracts a SlateError from any error chain.
func As(err error) (*SlateError, bool) {
	if err == nil {
		return nil, false
	}
	var se *SlateError
	if errors.As(err, &se) {
		return se, true
	}
	return nil, false
}

// ExitCodeOf returns the exit code corresponding to err.
func ExitCodeOf(err error) int {
	if err == nil {
		return ExitSuccess
	}
	if se, ok := As(err); ok && se.ExitCode != 0 {
		return se.ExitCode
	}
	return ExitConfigOrArgError
}
