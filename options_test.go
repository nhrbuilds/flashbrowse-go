package flashbrowse

import (
	"testing"
)

// pointerField is one optional option and the three states a caller can put it
// in: not set at all, set to its zero value, and set to a real value.
type pointerField struct {
	name      string
	command   string
	flag      string
	empty     func(*argFixture)
	emptyWant string
	value     func(*argFixture)
	want      string
	// noEmpty marks a field the public API refuses to leave empty, so only the
	// unset and value states are reachable.
	noEmpty bool
}

// pointerFields is every option the client stores as a pointer, which is what
// keeps "not set" and "set to the empty string" different.
var pointerFields = []pointerField{
	{"chrome path", "open", "--chrome-path",
		func(f *argFixture) { f.client.ChromePath = Ptr("") }, "",
		func(f *argFixture) { f.client.ChromePath = Ptr("/opt/chrome") }, "/opt/chrome", false},
	{"firefox path", "doctor", "--firefox-path",
		func(f *argFixture) { f.client.FirefoxPath = Ptr("") }, "",
		func(f *argFixture) { f.client.FirefoxPath = Ptr("/opt/firefox") }, "/opt/firefox", false},
	{"wss ca file", "bench", "--wss-ca-file",
		func(f *argFixture) { f.client.WSSCAFile = Ptr("") }, "",
		func(f *argFixture) { f.client.WSSCAFile = Ptr("/tmp/ca.pem") }, "/tmp/ca.pem", false},
	{"open session id", "open", "--session-id",
		func(f *argFixture) { f.open.SessionID = Ptr("") }, "",
		func(f *argFixture) { f.open.SessionID = Ptr("demo") }, "demo", false},
	{"act session id", "act", "--session-id",
		nil, "",
		func(f *argFixture) { f.act.SessionID = "demo" }, "demo", true},
	{"act value", "act", "--value",
		func(f *argFixture) { f.act.Value = Ptr("") }, "",
		func(f *argFixture) { f.act.Value = Ptr("typed text") }, "typed text", false},
	{"open cdp url", "open", "--cdp-url",
		func(f *argFixture) { f.open.CDPURL = Ptr("") }, "",
		func(f *argFixture) { f.open.CDPURL = Ptr("ws://127.0.0.1:9222/devtools/browser/x") }, "ws://127.0.0.1:9222/devtools/browser/x", false},
	{"open bidi url", "open", "--bidi-url",
		func(f *argFixture) { f.open.BidiURL = Ptr("") }, "",
		func(f *argFixture) { f.open.BidiURL = Ptr("ws://127.0.0.1:9223") }, "ws://127.0.0.1:9223", false},
	{"open user data dir", "open", "--user-data-dir",
		func(f *argFixture) { f.open.UserDataDir = Ptr("") }, "",
		func(f *argFixture) { f.open.UserDataDir = Ptr("/tmp/profile") }, "/tmp/profile", false},
	{"open out", "open", "--out",
		func(f *argFixture) { f.open.Out = Ptr("") }, "",
		func(f *argFixture) { f.open.Out = Ptr("/tmp/tree.txt") }, "/tmp/tree.txt", false},
	{"open section", "open", "--section",
		func(f *argFixture) { f.open.Section = Ptr("") }, "",
		func(f *argFixture) { f.open.Section = Ptr("s2") }, "s2", false},
	{"open max depth", "open", "--max-depth",
		func(f *argFixture) { f.open.MaxDepth = Ptr(0) }, "0",
		func(f *argFixture) { f.open.MaxDepth = Ptr(3) }, "3", false},
	{"open target", "open", "--target",
		func(f *argFixture) { f.open.Target = Ptr(0) }, "0",
		func(f *argFixture) { f.open.Target = Ptr(5) }, "5", false},
	{"open auto outline tokens", "open", "--auto-outline-tokens",
		func(f *argFixture) { f.open.AutoOutlineTokens = Ptr(0) }, "0",
		func(f *argFixture) { f.open.AutoOutlineTokens = Ptr(100) }, "100", false},
	{"act section", "act", "--section",
		func(f *argFixture) { f.act.Section = Ptr("") }, "",
		func(f *argFixture) { f.act.Section = Ptr("s3") }, "s3", false},
	{"act auto outline tokens", "act", "--auto-outline-tokens",
		func(f *argFixture) { f.act.AutoOutlineTokens = Ptr(0) }, "0",
		func(f *argFixture) { f.act.AutoOutlineTokens = Ptr(64) }, "64", false},
	{"dump out", "dump", "--out",
		func(f *argFixture) { f.dump.Out = Ptr("") }, "",
		func(f *argFixture) { f.dump.Out = Ptr("/tmp/dump.md") }, "/tmp/dump.md", false},
	{"dump section", "dump", "--section",
		func(f *argFixture) { f.dump.Section = Ptr("") }, "",
		func(f *argFixture) { f.dump.Section = Ptr("body") }, "body", false},
	{"dump max depth", "dump", "--max-depth",
		func(f *argFixture) { f.dump.MaxDepth = Ptr(0) }, "0",
		func(f *argFixture) { f.dump.MaxDepth = Ptr(9) }, "9", false},
	{"dump min words", "dump", "--min-words",
		func(f *argFixture) { f.dump.MinWords = Ptr(0) }, "0",
		func(f *argFixture) { f.dump.MinWords = Ptr(50) }, "50", false},
	{"stats limit", "stats", "--limit",
		func(f *argFixture) { f.stats.Limit = Ptr(0) }, "0",
		func(f *argFixture) { f.stats.Limit = Ptr(200) }, "200", false},
	{"no sandbox", "open", "--no-sandbox",
		func(f *argFixture) { f.client.NoSandbox = Ptr(false) }, "false",
		func(f *argFixture) { f.client.NoSandbox = Ptr(true) }, "true", false},
	{"allow file", "close", "--allow-file",
		func(f *argFixture) { f.client.AllowFile = Ptr(false) }, "false",
		func(f *argFixture) { f.client.AllowFile = Ptr(true) }, "true", false},
	{"setup chrome", "setup", "--chrome",
		func(f *argFixture) { f.setup.Chrome = Ptr(ChromeVariantShell) }, "shell",
		func(f *argFixture) { f.setup.Chrome = Ptr(ChromeVariantFull) }, "full", false},
	{"mcp cdp url", "mcp", "--cdp-url",
		func(f *argFixture) { f.mcp.CDPURL = Ptr("") }, "",
		func(f *argFixture) { f.mcp.CDPURL = Ptr("ws://127.0.0.1:9222") }, "ws://127.0.0.1:9222", false},
	{"mcp user data dir", "mcp", "--user-data-dir",
		func(f *argFixture) { f.mcp.UserDataDir = Ptr("") }, "",
		func(f *argFixture) { f.mcp.UserDataDir = Ptr("/tmp/profile") }, "/tmp/profile", false},
	{"mcp storage state root", "mcp", "--storage-state-root",
		func(f *argFixture) { f.mcp.StorageStateRoot = Ptr("") }, "",
		func(f *argFixture) { f.mcp.StorageStateRoot = Ptr("/tmp/state") }, "/tmp/state", false},
	{"mcp file root", "mcp", "--file-root",
		func(f *argFixture) { f.mcp.FileRoot = Ptr("") }, "",
		func(f *argFixture) { f.mcp.FileRoot = Ptr("/tmp/files") }, "/tmp/files", false},
}

// TestOptionUnsetRendersNothing is the "not set" state: the flag is absent.
func TestOptionUnsetRendersNothing(t *testing.T) {
	for _, field := range pointerFields {
		if field.noEmpty {
			// The API refuses an empty session id, so "not set" is not a state
			// a caller can reach for this one.
			continue
		}
		t.Run(field.name, func(t *testing.T) {
			fixture := &argFixture{}
			argv, err := fixture.argv(t, field.command)
			requireNoError(t, err, "render %s", field.command)
			if got := flagCount(argv, field.flag); got != 0 {
				t.Fatalf("%s appears %d times in %v although it was never set", field.flag, got, argv)
			}
		})
	}
}

// TestOptionEmptyIsJoined is the "set to zero" state: it renders, so the
// binary sees the empty value rather than the client's default.
func TestOptionEmptyIsJoined(t *testing.T) {
	for _, field := range pointerFields {
		if field.noEmpty {
			continue
		}
		t.Run(field.name, func(t *testing.T) {
			fixture := &argFixture{}
			field.empty(fixture)
			argv, err := fixture.argv(t, field.command)
			requireNoError(t, err, "render %s", field.command)
			got, present := flagValue(argv, field.flag)
			if !present {
				t.Fatalf("%s is missing from %v although it was set", field.flag, argv)
			}
			if got != field.emptyWant {
				t.Fatalf("%s = %q, want %q", field.flag, got, field.emptyWant)
			}
			if field.emptyWant == "" && joinedCount(argv, field.flag) != 1 {
				t.Fatalf("an empty value must be joined as %s=: %v", field.flag, argv)
			}
		})
	}
}

// TestOptionValueRendersOnce is the "set to a real value" state: it renders
// exactly once, with the value the caller gave.
func TestOptionValueRendersOnce(t *testing.T) {
	for _, field := range pointerFields {
		t.Run(field.name, func(t *testing.T) {
			fixture := &argFixture{}
			field.value(fixture)
			argv, err := fixture.argv(t, field.command)
			requireNoError(t, err, "render %s", field.command)
			if got := flagCount(argv, field.flag); got != 1 {
				t.Fatalf("%s appears %d times in %v, want once", field.flag, got, argv)
			}
			got, present := flagValue(argv, field.flag)
			if !present || got != field.want {
				t.Fatalf("%s = %q (present %v), want %q", field.flag, got, present, field.want)
			}
		})
	}
}

// TestValuesWithSpacesAndDashesArePassedThrough is the escaping half of the
// option contract: a value with a space stays one argv entry, and a value that
// starts with a dash is joined so the binary does not read it as a flag.
func TestValuesWithSpacesAndDashesArePassedThrough(t *testing.T) {
	cases := []struct {
		name  string
		set   func(*argFixture)
		flag  string
		value string
		argv  int
	}{
		{"path with a space", func(f *argFixture) { f.client.ChromePath = Ptr("/opt/my chrome/chrome") },
			"--chrome-path", "/opt/my chrome/chrome", 2},
		{"session id with a space", func(f *argFixture) { f.open.SessionID = Ptr("my session") },
			"--session-id", "my session", 2},
		{"section that reads as a flag", func(f *argFixture) { f.open.Section = Ptr("-odd") },
			"--section", "-odd", 1},
		{"empty out", func(f *argFixture) { f.open.Out = Ptr("") }, "--out", "", 1},
		{"value that reads as a flag", func(f *argFixture) { f.act.Value = Ptr("--not-a-flag") },
			"--value", "--not-a-flag", 1},
		{"out with an equals sign", func(f *argFixture) { f.dump.Out = Ptr("a=b") }, "--out", "a=b", 2},
		{"file root that reads as a flag", func(f *argFixture) { f.mcp.FileRoot = Ptr("-tmp") },
			"--file-root", "-tmp", 1},
	}
	for _, oneCase := range cases {
		t.Run(oneCase.name, func(t *testing.T) {
			fixture := &argFixture{}
			oneCase.set(fixture)
			command := "open"
			if oneCase.flag == "--file-root" {
				command = "mcp"
			}
			if oneCase.flag == "--out" && fixture.dump.Out != nil {
				command = "dump"
			}
			if oneCase.flag == "--value" {
				command = "act"
			}
			argv, err := fixture.argv(t, command)
			requireNoError(t, err, "render %s", command)
			got, present := flagValue(argv, oneCase.flag)
			if !present || got != oneCase.value {
				t.Fatalf("%s = %q (present %v), want %q in %v", oneCase.flag, got, present, oneCase.value, argv)
			}
			if entries := flagCount(argv, oneCase.flag); entries != 1 {
				t.Fatalf("%s appears %d times in %v", oneCase.flag, entries, argv)
			}
			// A joined value is one argv entry; a plain one is two.
			if oneCase.argv == 1 {
				for _, argument := range argv {
					if argument == oneCase.flag {
						t.Fatalf("%s was not joined, so %q could read as a flag: %v", oneCase.flag, oneCase.value, argv)
					}
				}
			}
		})
	}
}
