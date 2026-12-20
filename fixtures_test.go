package flashbrowse

import (
	"strings"
	"testing"
)

// argFixture holds every option struct one command can receive, so a table can
// set exactly one option and ask what the client would run.
type argFixture struct {
	client ClientOptions
	open   OpenOptions
	act    ActOptions
	dump   DumpOptions
	bench  BenchOptions
	setup  SetupOptions
	doctor DoctorOptions
	stats  StatsOptions
	update UpdateOptions
	close  CloseOptions
	mcp    MCPOptions
}

// positional arguments each command's builders need.
func (f *argFixture) argv(t *testing.T, command string) ([]string, error) {
	t.Helper()
	client := NewClient(&f.client)
	var args []string
	var err error
	switch command {
	case "open":
		args = openArgs("example.com", &f.open)
	case "act":
		args, err = actArgs(7, &f.act)
	case "dump":
		args, err = dumpArgs("example.com", &f.dump)
	case "bench":
		args = benchArgs([]string{"example.com"}, &f.bench)
	case "setup":
		args, err = setupArgs(&f.setup)
	case "doctor":
		args = doctorArgs(&f.doctor)
	case "stats":
		args = statsArgs(&f.stats)
	case "update":
		args = []string{"update"}
		if f.update.Check {
			args = append(args, "--check")
		}
	case "close":
		args = closeArgs(f.close.SessionID)
	case "mcp":
		args = mcpArgs(&f.mcp)
	default:
		t.Fatalf("no builder for command %q", command)
	}
	if err != nil {
		return nil, err
	}
	return client.argv(args)
}

// flagCount is how many times a long flag appears in an argument list, in
// either the "--flag value" or the "--flag=value" form.
func flagCount(argv []string, flag string) int {
	count := 0
	for _, argument := range argv {
		if argument == flag || strings.HasPrefix(argument, flag+"=") {
			count++
		}
	}
	return count
}

// joinedCount is how many entries of an argument list carry a flag in the
// joined "--flag=value" form.
func joinedCount(argv []string, flag string) int {
	count := 0
	for _, argument := range argv {
		if strings.HasPrefix(argument, flag+"=") {
			count++
		}
	}
	return count
}

// flagValue is the value rendered for a flag, and whether the flag is present.
func flagValue(argv []string, flag string) (string, bool) {
	for index, argument := range argv {
		if argument == flag && index+1 < len(argv) {
			return argv[index+1], true
		}
		if strings.HasPrefix(argument, flag+"=") {
			return strings.TrimPrefix(argument, flag+"="), true
		}
	}
	return "", false
}

// commandOf is the command word of an argument list, skipping the global flags
// that precede it.
func commandOf(t *testing.T, argv []string) string {
	t.Helper()
	for index := 0; index < len(argv); index++ {
		if commands[argv[index]] {
			return argv[index]
		}
		if valueFlags[argv[index]] {
			index++
		}
	}
	t.Fatalf("no command word in %v", argv)
	return ""
}

// specCommands are the command names the generated CLI surface lists.
func specCommands(_ *testing.T) []string {
	return []string{"mcp", "open", "act", "dump", "bench", "setup", "doctor", "stats", "update", "close"}
}
