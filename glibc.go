package flashbrowse

// glibcState is what a probe could say about this host's C library.
type glibcState int

const (
	// glibcPresent means the host has glibc and the probe read its version.
	glibcPresent glibcState = iota

	// glibcAbsent means the host's C library is demonstrably not glibc.
	glibcAbsent

	// glibcUnknown means no probe could say which C library the host has.
	//
	// It is a different answer from glibcAbsent: a minimal container with no
	// ldd on PATH still has a C library, so refusing its archive as unrunnable
	// diagnoses the host wrongly. Only a probe that positively found another
	// C library (or none at all) reports absence.
	glibcUnknown
)
