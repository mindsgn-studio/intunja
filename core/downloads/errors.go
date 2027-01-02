package downloads

// ErrorCode identifies a downloads manager error so each UI can translate it
// into its own language.
type ErrorCode string

// Error codes returned by this package.
const (
	CodeDuplicate               ErrorCode = "duplicate"
	CodeQueueFull               ErrorCode = "queue_full"
	CodeInvalidSource           ErrorCode = "invalid_source"
	CodeInvalidSourceDetail     ErrorCode = "invalid_source_detail"
	CodeInvalidSourceNoInfoHash ErrorCode = "invalid_source_no_info_hash"
	CodeInvalidSourceNoFile     ErrorCode = "invalid_source_no_file"
	CodeNotFound                ErrorCode = "not_found"
	CodeClosed                  ErrorCode = "closed"
	CodeConfigRequired          ErrorCode = "config_required"
	CodeCreateDownloadDirectory ErrorCode = "create_download_directory"
	CodeCreateDataDirectory     ErrorCode = "create_data_directory"
	CodeDataDirLocked           ErrorCode = "data_dir_locked"
	CodeOpenTorrentDatabase     ErrorCode = "open_torrent_database"
	CodeConfigureTorrentEngine  ErrorCode = "configure_torrent_engine"
	CodeSaveSettings            ErrorCode = "save_settings"
	CodeAddMagnet               ErrorCode = "add_magnet"
	CodeAddTorrentFile          ErrorCode = "add_torrent_file"
)

// Error is a typed manager error. UI layers translate Code into a message in
// their own language. Detail holds extra context for codes that need it, and
// Err keeps the underlying cause.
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

var (
	// ErrDuplicate means a torrent with the same info hash is already added.
	ErrDuplicate error = &Error{Code: CodeDuplicate}
	// ErrQueueFull means the concurrent download limit is reached.
	ErrQueueFull error = &Error{Code: CodeQueueFull}
	// ErrInvalid means the magnet link or torrent file is not valid.
	ErrInvalid error = &Error{Code: CodeInvalidSource}
	// ErrNotFound means no torrent has this info hash.
	ErrNotFound error = &Error{Code: CodeNotFound}
	// ErrClosed means the manager was closed.
	ErrClosed error = &Error{Code: CodeClosed}

	errManagerClosed = ErrClosed
)

func invalidSourceDetail(detail string) error {
	return &Error{Code: CodeInvalidSourceDetail, Detail: detail, Err: ErrInvalid}
}

func invalidSourceNoInfoHash() error {
	return &Error{Code: CodeInvalidSourceNoInfoHash, Err: ErrInvalid}
}

func invalidSourceNoFile() error {
	return &Error{Code: CodeInvalidSourceNoFile, Err: ErrInvalid}
}

func wrapError(code ErrorCode, err error) error {
	return &Error{Code: code, Err: err}
}
