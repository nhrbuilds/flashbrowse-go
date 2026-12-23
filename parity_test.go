package flashbrowse

import (
	"encoding/json"
	"go/ast"
	"go/doc"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The two flags the binary owns rather than any typed option: the CLI front end
// handles them, and this client's passthrough forwards them.
var selfFlags = map[string]bool{"--help": true, "--version": true}

// specFlag is one flag of the generated CLI surface.
type specFlag struct {
	Name          string   `json:"name"`
	Value         string   `json:"value"`
	OptionalValue bool     `json:"optional_value"`
	Possible      []string `json:"possible_values"`
}

// specEntry is one command's flags, or the global block's.
type specEntry struct {
	Flags []specFlag `json:"flags"`
}

// cliSpec is spec/cli-flags.json, generated from the binary's own --help.
type cliSpec struct {
	Global   specEntry            `json:"global"`
	Commands map[string]specEntry `json:"commands"`
}

func loadCLISpec(t *testing.T) *cliSpec {
	t.Helper()
	contents, err := os.ReadFile(filepath.Join(repoRoot(t), "spec", "cli-flags.json"))
	requireNoError(t, err, "read spec/cli-flags.json")
	var parsed cliSpec
	requireNoError(t, json.Unmarshal(contents, &parsed), "parse spec/cli-flags.json")
	return &parsed
}

// flagNames are the long flags an argument list renders.
func flagNames(argv []string) map[string]bool {
	names := map[string]bool{}
	for _, argument := range argv {
		if strings.HasPrefix(argument, "--") {
			names[strings.SplitN(argument, "=", 2)[0]] = true
		}
	}
	return names
}

// populatedGlobalOptions sets every global option, so the rendered flags cover
// the whole global surface.
func populatedGlobalOptions() ClientOptions {
	return ClientOptions{
		Engine:         EngineFirefox,
		ChromePath:     Ptr("/opt/chrome"),
		FirefoxPath:    Ptr("/opt/firefox"),
		ChromeVariant:  ChromeVariantFull,
		WSSCAFile:      Ptr("/tmp/ca.pem"),
		WSSInsecure:    true,
		ResourcePolicy: ResourcePolicyFullRender,
		StealthProfile: StealthProfileWindows,
		NoSandbox:      Ptr(true),
		AllowFile:      Ptr(true),
		AllowLinkLocal: Ptr(true),
		TreeFormat:     TreeFormatCompact,
		Verbose:        true,
		LogFormat:      LogFormatJSON,
	}
}

// renderedTreeOptions sets every tree option.
func renderedTreeOptions() TreeOptions {
	return TreeOptions{
		Geometry: true, MaxDepth: Ptr(3), Target: Ptr(5), Out: Ptr("/tmp/tree.txt"),
		OutlineOptions: OutlineOptions{AutoOutlineTokens: Ptr(100), Section: Ptr("s2"), Page: Ptr(40), Outline: true},
	}
}

// renderedFlags is the flag set the typed API renders, globally and per
// command, with every option set.
func renderedFlags(t *testing.T) (map[string]bool, map[string]map[string]bool) {
	t.Helper()
	options := populatedGlobalOptions()
	global, err := options.globalArgs()
	requireNoError(t, err, "render the global flags")
	globalFlags := flagNames(global)
	// --text-only and --full-render cannot sit in one argv: the client refuses
	// the pair, as the native parser does. Each is rendered on its own, so both
	// are still proven reachable.
	for _, only := range []ClientOptions{{TextOnly: true}, {FullRender: true}} {
		rendered, err := only.globalArgs()
		requireNoError(t, err, "render one resource policy flag alone")
		for name := range flagNames(rendered) {
			globalFlags[name] = true
		}
	}

	tree := renderedTreeOptions()
	perCommand := map[string]map[string]bool{}
	perCommand["open"] = flagNames(openArgs("example.com", &OpenOptions{
		SessionID: Ptr("demo"), CDPURL: Ptr("ws://127.0.0.1:9222"),
		BidiURL: Ptr("ws://127.0.0.1:9223"), UserDataDir: Ptr("/tmp/profile"),
		TreeOptions: tree,
	}))
	act, err := actArgs(7, &ActOptions{
		SessionID: "demo", Action: ActionFill, Value: Ptr("text"),
		OutlineOptions: tree.OutlineOptions,
	})
	requireNoError(t, err, "render act")
	perCommand["act"] = flagNames(act)
	dump, err := dumpArgs("example.com", &DumpOptions{
		Format: DumpFormatMarkdown, NoPrune: true, Strict: true, MinWords: Ptr(5), TreeOptions: tree,
	})
	requireNoError(t, err, "render dump")
	perCommand["dump"] = flagNames(dump)
	perCommand["bench"] = flagNames(benchArgs([]string{"example.com"}, &BenchOptions{Geometry: true}))
	setup, err := setupArgs(&SetupOptions{Force: true, Chrome: Ptr(ChromeVariantFull)})
	requireNoError(t, err, "render setup")
	perCommand["setup"] = flagNames(setup)
	perCommand["doctor"] = flagNames(doctorArgs(&DoctorOptions{JSON: true}))
	perCommand["stats"] = flagNames(statsArgs(&StatsOptions{Limit: Ptr(10), JSON: true}))
	perCommand["update"] = flagNames([]string{"update", "--check"})
	perCommand["close"] = flagNames(closeArgs("demo"))
	perCommand["mcp"] = flagNames(mcpArgs(&MCPOptions{
		CDPURL: Ptr("ws://127.0.0.1:9222"), BidiURL: Ptr("ws://127.0.0.1:9223"),
		UserDataDir: Ptr("/tmp/profile"), StorageStateRoot: Ptr("/tmp/state"), FileRoot: Ptr("/tmp/files"),
	}))
	return globalFlags, perCommand
}

// missingTypedFlags lists spec flags no typed option renders, as
// "<command> <flag>".
func missingTypedFlags(t *testing.T) []string {
	t.Helper()
	spec := loadCLISpec(t)
	globalRendered, perCommand := renderedFlags(t)
	var missing []string
	specGlobal := map[string]bool{}
	for _, flag := range spec.Global.Flags {
		specGlobal[flag.Name] = true
		if !selfFlags[flag.Name] && !globalRendered[flag.Name] {
			missing = append(missing, "global "+flag.Name)
		}
	}
	commands := make([]string, 0, len(spec.Commands))
	for command := range spec.Commands {
		commands = append(commands, command)
	}
	sort.Strings(commands)
	for _, command := range commands {
		rendered := perCommand[command]
		for _, flag := range spec.Commands[command].Flags {
			if selfFlags[flag.Name] || specGlobal[flag.Name] || rendered[flag.Name] {
				continue
			}
			missing = append(missing, command+" "+flag.Name)
		}
	}
	return missing
}

// unknownTypedFlags lists flags a typed option renders that the binary does not
// accept.
func unknownTypedFlags(t *testing.T) []string {
	t.Helper()
	spec := loadCLISpec(t)
	globalRendered, perCommand := renderedFlags(t)
	accepted := map[string]bool{}
	for _, flag := range spec.Global.Flags {
		accepted[flag.Name] = true
	}
	var extra []string
	for name := range globalRendered {
		if !accepted[name] {
			extra = append(extra, "global "+name)
		}
	}
	commands := make([]string, 0, len(perCommand))
	for command := range perCommand {
		commands = append(commands, command)
	}
	sort.Strings(commands)
	for _, command := range commands {
		entry, known := spec.Commands[command]
		if !known {
			extra = append(extra, command+" (no such command)")
			continue
		}
		allowed := map[string]bool{}
		for _, flag := range entry.Flags {
			allowed[flag.Name] = true
		}
		for name := range perCommand[command] {
			if !allowed[name] {
				extra = append(extra, command+" "+name)
			}
		}
	}
	sort.Strings(extra)
	return extra
}

// undocumentedExports lists exported declarations of this package that carry no
// documentation, which is what "the package ships its types" means for Go: a
// caller reads the API from the package's own doc comments.
func undocumentedExports(t *testing.T) string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	requireNoError(t, err, "list the package files")

	fset := token.NewFileSet()
	parsed := map[string]*ast.File{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, parser.ParseComments)
		requireNoError(t, err, "%s", "parse "+name)
		parsed[name] = file
	}
	pkg, err := doc.NewFromFiles(fset, filesOf(parsed), "github.com/nhrbuilds/flashbrowse-go")
	requireNoError(t, err, "build the package documentation")

	var missing []string
	for _, oneType := range pkg.Types {
		if oneType.Doc == "" {
			missing = append(missing, "type "+oneType.Name)
		}
		for _, method := range oneType.Methods {
			if method.Doc == "" {
				missing = append(missing, "method "+oneType.Name+"."+method.Name)
			}
		}
		for _, function := range oneType.Funcs {
			if function.Doc == "" {
				missing = append(missing, "function "+function.Name)
			}
		}
	}
	for _, function := range pkg.Funcs {
		if function.Doc == "" {
			missing = append(missing, "func "+function.Name)
		}
	}
	for _, value := range append(append([]*doc.Value{}, pkg.Consts...), pkg.Vars...) {
		for _, name := range value.Names {
			if value.Doc == "" {
				missing = append(missing, "value "+name)
			}
		}
	}
	for fileName, file := range parsed {
		for _, declaration := range file.Decls {
			general, ok := declaration.(*ast.GenDecl)
			if !ok || general.Tok != token.TYPE {
				continue
			}
			for _, specification := range general.Specs {
				typeSpec, ok := specification.(*ast.TypeSpec)
				if !ok {
					continue
				}
				structure, ok := typeSpec.Type.(*ast.StructType)
				if !ok {
					continue
				}
				for _, field := range structure.Fields.List {
					if len(field.Names) == 0 {
						continue
					}
					for _, fieldName := range field.Names {
						if !fieldName.IsExported() {
							continue
						}
						if field.Doc == nil && field.Comment == nil {
							missing = append(missing,
								fieldName.Name+" (field of "+typeSpec.Name.Name+" in "+fileName+")")
						}
					}
				}
			}
		}
	}
	sort.Strings(missing)
	return strings.Join(missing, "\n")
}

// filesOf is the parsed files in a stable order.
func filesOf(parsed map[string]*ast.File) []*ast.File {
	names := make([]string, 0, len(parsed))
	for name := range parsed {
		names = append(names, name)
	}
	sort.Strings(names)
	files := make([]*ast.File, 0, len(names))
	for _, name := range names {
		files = append(files, parsed[name])
	}
	return files
}
