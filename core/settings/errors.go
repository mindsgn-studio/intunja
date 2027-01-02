package settings

// ErrorCode identifies a settings error so each UI can translate it into its
// own language.
type ErrorCode string

// Error codes returned by this package.
const (
	CodeDownloadDirEmpty       ErrorCode = "download_dir_empty"
	CodeDownloadDirInvalidChar ErrorCode = "download_dir_invalid_char"
	CodeMaxConcurrentRange     ErrorCode = "max_concurrent_range"
	CodeRateLimitsNegative     ErrorCode = "rate_limits_negative"
	CodeIncomingPortRange      ErrorCode = "incoming_port_range"
	CodeUnknownTheme           ErrorCode = "unknown_theme"
	CodeRead                   ErrorCode = "read"
	CodeCreateDirectory        ErrorCode = "create_directory"
	CodeWrite                  ErrorCode = "write"
	CodeSync                   ErrorCode = "sync"
	CodeClose                  ErrorCode = "close"
	CodeReplace                ErrorCode = "replace"
)

// Error is a typed settings error. UI layers translate Code into a message in
// their own language. Detail holds the offending value for codes that need
// one, and Err keeps the underlying cause.
type Error struct {
	Code   ErrorCode
	Detail string
	Err    error
}

// Error returns a technical description for logs and tests. UIs must
// translate Code instead of showing this text.
func (e *Error) Error() string {
	if e.Detail != "" {
		return string(e.Code) + ": " + e.Detail
	}
	if e.Err != nil {
		return string(e.Code) + ": " + e.Err.Error()
	}
	return string(e.Code)
}

// Unwrap returns the underlying cause, if any.
func (e *Error) Unwrap() error { return e.Err }

func wrapError(code ErrorCode, err error) error {
	return &Error{Code: code, Err: err}
}
