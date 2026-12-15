package contract

// Exit codes describe the command result only — never whether the hardware passed.
const (
	ExitOK      = 0 // all selected modules collected with status ok
	ExitError   = 1 // argument error or command-level failure
	ExitPartial = 2 // one or more modules non-ok (missing / partial / error)
)
