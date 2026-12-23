package flashbrowse

import (
	"strings"
	"testing"
)

// flagOptions maps every flag of the generated CLI surface to the typed option
// that renders it. A flag with no entry here fails the matrix, which is the
// point: a native flag a client cannot reach is a gap in the client.
var flagOptions = map[string]func(*argFixture){
	// global flags
	"--engine":           func(f *argFixture) { f.client.Engine = EngineFirefox },
	"--chrome-path":      func(f *argFixture) { f.client.ChromePath = Ptr("/opt/chrome") },
	"--firefox-path":     func(f *argFixture) { f.client.FirefoxPath = Ptr("/opt/firefox") },
	"--chrome-variant":   func(f *argFixture) { f.client.ChromeVariant = ChromeVariantFull },
	"--text-only":        func(f *argFixture) { f.client.TextOnly = true },
	"--full-render":      func(f *argFixture) { f.client.FullRender = true },
	"--resource-policy":  func(f *argFixture) { f.client.ResourcePolicy = ResourcePolicyFullRender },
	"--stealth-profile":  func(f *argFixture) { f.client.StealthProfile = StealthProfileWindows },
	"--wss-ca-file":      func(f *argFixture) { f.client.WSSCAFile = Ptr("/tmp/ca.pem") },
	"--wss-insecure":     func(f *argFixture) { f.client.WSSInsecure = true },
	"--no-sandbox":       func(f *argFixture) { f.client.NoSandbox = Ptr(true) },
	"--allow-file":       func(f *argFixture) { f.client.AllowFile = Ptr(true) },
	"--allow-link-local": func(f *argFixture) { f.client.AllowLinkLocal = Ptr(true) },
	"--verbose":          func(f *argFixture) { f.client.Verbose = true },
	"--log-format":       func(f *argFixture) { f.client.LogFormat = LogFormatJSON },
	"--tree-format":      func(f *argFixture) { f.client.TreeFormat = TreeFormatCompact },

	// flags of one command, or of the commands that share them
	"--session-id": func(f *argFixture) {
		f.open.SessionID = Ptr("demo")
		f.act.SessionID = "demo"
		f.close.SessionID = "demo"
	},
	"--cdp-url": func(f *argFixture) {
		f.open.CDPURL = Ptr("ws://127.0.0.1:9222/devtools/browser/x")
		f.mcp.CDPURL = Ptr("ws://127.0.0.1:9222")
	},
	"--bidi-url": func(f *argFixture) {
		f.open.BidiURL = Ptr("ws://127.0.0.1:9223")
		f.mcp.BidiURL = Ptr("ws://127.0.0.1:9223")
	},
	"--user-data-dir": func(f *argFixture) {
		f.open.UserDataDir = Ptr("/tmp/profile")
		f.mcp.UserDataDir = Ptr("/tmp/profile")
	},
	"--geometry": func(f *argFixture) {
		f.open.Geometry = true
		f.dump.Geometry = true
		f.bench.Geometry = true
	},
	"--max-depth": func(f *argFixture) {
		f.open.MaxDepth = Ptr(3)
		f.dump.MaxDepth = Ptr(3)
	},
	"--target": func(f *argFixture) {
		f.open.Target = Ptr(5)
		f.dump.Target = Ptr(5)
	},
	"--out": func(f *argFixture) {
		f.open.Out = Ptr("/tmp/tree.txt")
		f.dump.Out = Ptr("/tmp/tree.txt")
	},
	"--outline": func(f *argFixture) {
		f.open.Outline = true
		f.dump.Outline = true
		f.act.Outline = true
	},
	"--auto-outline-tokens": func(f *argFixture) {
		f.open.AutoOutlineTokens = Ptr(100)
		f.dump.AutoOutlineTokens = Ptr(100)
		f.act.AutoOutlineTokens = Ptr(100)
	},
	"--section": func(f *argFixture) {
		f.open.Section = Ptr("s2")
		f.dump.Section = Ptr("s2")
		f.act.Section = Ptr("s2")
	},
	"--page": func(f *argFixture) {
		f.open.Page = Ptr(40)
		f.dump.Page = Ptr(40)
		f.act.Page = Ptr(40)
	},
	"--action":    func(f *argFixture) { f.act.Action = ActionFill },
	"--value":     func(f *argFixture) { f.act.Value = Ptr("text") },
	"--format":    func(f *argFixture) { f.dump.Format = DumpFormatFidelity },
	"--no-prune":  func(f *argFixture) { f.dump.NoPrune = true },
	"--strict":    func(f *argFixture) { f.dump.Strict = true },
	"--min-words": func(f *argFixture) { f.dump.MinWords = Ptr(50) },
	"--force":     func(f *argFixture) { f.setup.Force = true },
	"--chrome":    func(f *argFixture) { f.setup.Chrome = Ptr(ChromeVariantFull) },
	"--json":      func(f *argFixture) { f.doctor.JSON = true; f.stats.JSON = true },
	"--limit":     func(f *argFixture) { f.stats.Limit = Ptr(10) },
	"--check":     func(f *argFixture) { f.update.Check = true },
	"--storage-state-root": func(f *argFixture) {
		f.mcp.StorageStateRoot = Ptr("/tmp/state")
	},
	"--file-root": func(f *argFixture) { f.mcp.FileRoot = Ptr("/tmp/files") },
}

// TestFlagMatrixSet is one case per flag a command accepts: with that option
// set, the flag appears in that command's argv exactly once. It fails when a
// typed option is not wired into the command that documents it.
func TestFlagMatrixSet(t *testing.T) {
	spec := loadCLISpec(t)
	for _, command := range specCommands(t) {
		entry, known := spec.Commands[command]
		if !known {
			t.Fatalf("spec has no %s command", command)
		}
		for _, flag := range entry.Flags {
			if selfFlags[flag.Name] {
				continue
			}
			t.Run(command+"/"+flag.Name, func(t *testing.T) {
				set, known := flagOptions[flag.Name]
				if !known {
					t.Fatalf("%s is documented for %s and no typed option renders it", flag.Name, command)
				}
				fixture := &argFixture{}
				set(fixture)
				argv, err := fixture.argv(t, command)
				requireNoError(t, err, "render %s", command)
				if got := flagCount(argv, flag.Name); got != 1 {
					t.Fatalf("%s appears %d times in %v, want once", flag.Name, got, argv)
				}
				if commandOf(t, argv) != command {
					t.Fatalf("%v does not name the %s command", argv, command)
				}
			})
		}
	}
}

// TestFlagMatrixUnset is the other direction of the same table: a flag the
// caller did not set must not be in the argv. It fails when a builder invents a
// default the binary would act on.
func TestFlagMatrixUnset(t *testing.T) {
	spec := loadCLISpec(t)
	for _, command := range specCommands(t) {
		entry := spec.Commands[command]
		for _, flag := range entry.Flags {
			if selfFlags[flag.Name] {
				continue
			}
			// act and close require a session id, so an unset one is not a
			// flag the caller chose to leave out.
			if flag.Name == "--session-id" && (command == "act" || command == "close") {
				continue
			}
			t.Run(command+"/"+flag.Name, func(t *testing.T) {
				fixture := &argFixture{}
				argv, err := fixture.argv(t, command)
				requireNoError(t, err, "render %s", command)
				if got := flagCount(argv, flag.Name); got != 0 {
					t.Fatalf("%s appears %d times in %v although it was never set", flag.Name, got, argv)
				}
			})
		}
	}
}

// TestGlobalFlagsReachEveryCommand is the global half of the matrix: each of
// the 15 global flags is rendered once for every command, before the command
// word. It fails when a global flag is wired into some builders only.
func TestGlobalFlagsReachEveryCommand(t *testing.T) {
	spec := loadCLISpec(t)
	for _, flag := range spec.Global.Flags {
		if selfFlags[flag.Name] {
			continue
		}
		for _, command := range specCommands(t) {
			t.Run(flag.Name+"/"+command, func(t *testing.T) {
				set := flagOptions[flag.Name]
				fixture := &argFixture{}
				set(fixture)
				argv, err := fixture.argv(t, command)
				requireNoError(t, err, "render %s", command)
				if got := flagCount(argv, flag.Name); got != 1 {
					t.Fatalf("%s appears %d times in %v, want once", flag.Name, got, argv)
				}
				index := -1
				for position, argument := range argv {
					if argument == flag.Name || len(argument) > len(flag.Name) && argument[:len(flag.Name)+1] == flag.Name+"=" {
						index = position
						break
					}
				}
				commandIndex := -1
				for position, argument := range argv {
					if argument == command {
						commandIndex = position
						break
					}
				}
				if index > commandIndex {
					t.Fatalf("%s is rendered after the command word: %v", flag.Name, argv)
				}
			})
		}
	}
}

// TestFlagValuesAreTheOnesSet is the value half of the matrix, for one flag of
// each kind the client renders: an enum, an integer, a path, a joined value,
// and an explicit boolean.
func TestFlagValuesAreTheOnesSet(t *testing.T) {
	cases := []struct {
		name    string
		command string
		set     func(*argFixture)
		flag    string
		want    string
	}{
		{"engine", "open", func(f *argFixture) { f.client.Engine = EngineFirefox }, "--engine", "firefox"},
		{"chrome variant", "bench", func(f *argFixture) { f.client.ChromeVariant = ChromeVariantFull }, "--chrome-variant", "full"},
		{"resource policy", "doctor", func(f *argFixture) { f.client.ResourcePolicy = ResourcePolicyTextOnly }, "--resource-policy", "text-only"},
		{"stealth profile", "stats", func(f *argFixture) { f.client.StealthProfile = StealthProfileHostNative }, "--stealth-profile", "host-native"},
		{"log format", "update", func(f *argFixture) { f.client.LogFormat = LogFormatJSON }, "--log-format", "json"},
		{"tree format", "dump", func(f *argFixture) { f.client.TreeFormat = TreeFormatCompact }, "--tree-format", "compact"},
		{"max depth", "open", func(f *argFixture) { f.open.MaxDepth = Ptr(7) }, "--max-depth", "7"},
		{"target", "dump", func(f *argFixture) { f.dump.Target = Ptr(11) }, "--target", "11"},
		{"auto outline tokens", "act", func(f *argFixture) { f.act.AutoOutlineTokens = Ptr(250) }, "--auto-outline-tokens", "250"},
		{"min words", "dump", func(f *argFixture) { f.dump.MinWords = Ptr(50) }, "--min-words", "50"},
		{"stats limit", "stats", func(f *argFixture) { f.stats.Limit = Ptr(1000) }, "--limit", "1000"},
		{"dump format", "dump", func(f *argFixture) { f.dump.Format = DumpFormatAXTreeNested }, "--format", "axtree-nested"},
		{"setup chrome", "setup", func(f *argFixture) { f.setup.Chrome = Ptr(ChromeVariantShell) }, "--chrome", "shell"},
		{"action", "act", func(f *argFixture) { f.act.Action = ActionDragAndDrop }, "--action", "drag_and_drop"},
		{"section", "open", func(f *argFixture) { f.open.Section = Ptr("results") }, "--section", "results"},
		{"page", "act", func(f *argFixture) { f.act.Page = Ptr(12) }, "--page", "12"},
		{"no sandbox false", "open", func(f *argFixture) { f.client.NoSandbox = Ptr(false) }, "--no-sandbox", "false"},
		{"allow file true", "open", func(f *argFixture) { f.client.AllowFile = Ptr(true) }, "--allow-file", "true"},
		{"allow link local false", "mcp", func(f *argFixture) { f.client.AllowLinkLocal = Ptr(false) }, "--allow-link-local", "false"},
	}
	for _, oneCase := range cases {
		t.Run(oneCase.name, func(t *testing.T) {
			fixture := &argFixture{}
			oneCase.set(fixture)
			argv, err := fixture.argv(t, oneCase.command)
			requireNoError(t, err, "render %s", oneCase.command)
			got, present := flagValue(argv, oneCase.flag)
			if !present {
				t.Fatalf("%s is missing from %v", oneCase.flag, argv)
			}
			if got != oneCase.want {
				t.Fatalf("%s = %q, want %q", oneCase.flag, got, oneCase.want)
			}
		})
	}
}

// TestInvalidChoicesAreRefusedPerEnum is one case per enum-typed option: a
// value the binary does not accept is refused before anything is spawned, and
// the message lists what it does accept.
func TestInvalidChoicesAreRefusedPerEnum(t *testing.T) {
	cases := []struct {
		name    string
		command string
		set     func(*argFixture)
		allowed string
	}{
		{"engine", "open", func(f *argFixture) { f.client.Engine = Engine("webkit") }, "chrome, chromium, firefox"},
		{"chrome variant", "open", func(f *argFixture) { f.client.ChromeVariant = ChromeVariant("headless") }, "shell, full"},
		{"resource policy", "open", func(f *argFixture) { f.client.ResourcePolicy = ResourcePolicy("minimal") }, "agent-default, text-only, full-render"},
		{"stealth profile", "open", func(f *argFixture) { f.client.StealthProfile = StealthProfile("macos") }, "host-native, windows"},
		{"log format", "open", func(f *argFixture) { f.client.LogFormat = LogFormat("yaml") }, "text, json"},
		{"tree format", "open", func(f *argFixture) { f.client.TreeFormat = TreeFormat("rich") }, "text, compact"},
		{"dump format", "dump", func(f *argFixture) { f.dump.Format = DumpFormat("html") }, "markdown, axtree, axtree-nested, raw, fidelity"},
		{"action", "act", func(f *argFixture) { f.act.Action = BrowserAction("swipe") }, "click, tap, double_click"},
		{"setup chrome", "setup", func(f *argFixture) { f.setup.Chrome = Ptr(ChromeVariant("mini")) }, "shell, full"},
	}
	for _, oneCase := range cases {
		t.Run(oneCase.name, func(t *testing.T) {
			fixture := &argFixture{}
			oneCase.set(fixture)
			argv, err := fixture.argv(t, oneCase.command)
			if err == nil {
				t.Fatalf("an invalid %s was accepted: %v", oneCase.name, argv)
			}
			if !strings.Contains(err.Error(), oneCase.allowed) {
				t.Fatalf("the refusal does not list the allowed values: %v", err)
			}
			if argv != nil {
				t.Fatalf("a refused option still produced argv: %v", argv)
			}
		})
	}
}

// TestEverySpecFlagHasAnOption fails when the matrix and the spec drift apart:
// a new native flag with no row here would otherwise go unnoticed until a user
// asked for it.
func TestEverySpecFlagHasAnOption(t *testing.T) {
	spec := loadCLISpec(t)
	var missing []string
	for _, flag := range spec.Global.Flags {
		if !selfFlags[flag.Name] {
			if _, known := flagOptions[flag.Name]; !known {
				missing = append(missing, "global "+flag.Name)
			}
		}
	}
	for _, command := range specCommands(t) {
		for _, flag := range spec.Commands[command].Flags {
			if selfFlags[flag.Name] {
				continue
			}
			if _, known := flagOptions[flag.Name]; !known {
				missing = append(missing, command+" "+flag.Name)
			}
		}
	}
	if len(missing) != 0 {
		t.Fatalf("flags with no typed option: %v", missing)
	}
	// The reverse: no entry of the table may name a flag the binary rejects.
	accepted := map[string]bool{}
	for _, flag := range spec.Global.Flags {
		accepted[flag.Name] = true
	}
	for _, command := range specCommands(t) {
		for _, flag := range spec.Commands[command].Flags {
			accepted[flag.Name] = true
		}
	}
	var unknown []string
	for name := range flagOptions {
		if !accepted[name] {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) != 0 {
		t.Fatalf("the flag table names flags the binary does not accept: %v", unknown)
	}
}
