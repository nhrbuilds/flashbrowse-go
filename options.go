package flashbrowse

import (
	"fmt"
	"log/slog"
	"strings"
	"time"
)

// Ptr returns a pointer to value, for the optional fields of the option
// structs: the difference between "not set, render nothing" and "set to the
// empty string, render --flag=" matters to the native CLI.
func Ptr[T any](value T) *T { return &value }

// Engine names the browser backend the CLI drives.
type Engine string

// The engines the native CLI accepts.
const (
	EngineChrome   Engine = "chrome"
	EngineChromium Engine = "chromium"
	EngineFirefox  Engine = "firefox"
)

// ChromeVariant names the Chromium build the CLI should prefer.
type ChromeVariant string

// The Chromium variants the native CLI accepts.
const (
	ChromeVariantShell ChromeVariant = "shell"
	ChromeVariantFull  ChromeVariant = "full"
)

// ResourcePolicy names how much of a page the CLI loads.
type ResourcePolicy string

// The resource policies the native CLI accepts.
const (
	ResourcePolicyAgentDefault ResourcePolicy = "agent-default"
	ResourcePolicyTextOnly     ResourcePolicy = "text-only"
	ResourcePolicyFullRender   ResourcePolicy = "full-render"
)

// StealthProfile names the browser fingerprint the CLI presents.
type StealthProfile string

// The stealth profiles the native CLI accepts.
const (
	StealthProfileHostNative StealthProfile = "host-native"
	StealthProfileWindows    StealthProfile = "windows"
)

// LogFormat names the shape of the CLI's own log lines.
type LogFormat string

// The log formats the native CLI accepts.
const (
	LogFormatText LogFormat = "text"
	LogFormatJSON LogFormat = "json"
)

// TreeFormat names the shape of the rendered accessibility tree.
type TreeFormat string

// The tree formats the native CLI accepts.
const (
	TreeFormatText    TreeFormat = "text"
	TreeFormatCompact TreeFormat = "compact"
)

// DumpFormat names the representation `dump` extracts.
type DumpFormat string

// The dump formats the native CLI accepts.
const (
	DumpFormatMarkdown     DumpFormat = "markdown"
	DumpFormatAXTree       DumpFormat = "axtree"
	DumpFormatAXTreeNested DumpFormat = "axtree-nested"
	DumpFormatRaw          DumpFormat = "raw"
	DumpFormatFidelity     DumpFormat = "fidelity"
)

// BrowserAction names the interaction `act` performs.
type BrowserAction string

// The actions the native CLI accepts.
const (
	ActionClick       BrowserAction = "click"
	ActionTap         BrowserAction = "tap"
	ActionDoubleClick BrowserAction = "double_click"
	ActionRightClick  BrowserAction = "right_click"
	ActionDragAndDrop BrowserAction = "drag_and_drop"
	ActionFill        BrowserAction = "fill"
	ActionHover       BrowserAction = "hover"
	ActionPressKey    BrowserAction = "press_key"
	ActionScroll      BrowserAction = "scroll"
	ActionSelect      BrowserAction = "select"
	ActionUpload      BrowserAction = "upload"
)

var (
	engines          = []string{"chrome", "chromium", "firefox"}
	chromeVariants   = []string{"shell", "full"}
	resourcePolicies = []string{"agent-default", "text-only", "full-render"}
	stealthProfiles  = []string{"host-native", "windows"}
	logFormats       = []string{"text", "json"}
	treeFormats      = []string{"text", "compact"}
	dumpFormats      = []string{"markdown", "axtree", "axtree-nested", "raw", "fidelity"}
	browserActions   = []string{
		"click", "tap", "double_click", "right_click", "drag_and_drop",
		"fill", "hover", "press_key", "scroll", "select", "upload",
	}
)

// ClientOptions configures one client: where its executable comes from, the
// environment every command runs in, and the global flags every command
// receives.
//
// The global flags go before the command word, so one Client applies them to
// every command it runs. Everything that can be left unset is a pointer; a
// value that is set always renders, even when it is empty.
type ClientOptions struct {
	// BinaryPath is the executable to run. It wins over the environment, the
	// managed cache, PATH, and the pinned archive.
	BinaryPath string
	// CacheDir holds managed binaries and verified copies. It defaults to
	// $FLASHBROWSE_GO_CACHE, then to <user cache>/flashbrowse-go.
	CacheDir string
	// DownloadBaseURL replaces the release download URL, for a mirror.
	// $FLASHBROWSE_DOWNLOAD_BASE_URL is read when this is empty.
	DownloadBaseURL string
	// DownloadTimeout bounds one archive download; 0 selects 2 minutes.
	DownloadTimeout time.Duration
	// Cwd is the working directory of every command, and the base relative
	// paths are resolved against. Empty means this process's directory.
	Cwd string
	// Env is overlaid on this process's environment for every command.
	Env map[string]string
	// Pin overrides the bundled native pin. Leave it nil to use the pinned
	// release this package ships.
	Pin *Pin

	// Engine is the browser backend: chrome (default), chromium, or firefox.
	Engine Engine
	// ChromePath is an explicit Chromium binary; it overrides CHROME_PATH.
	ChromePath *string
	// FirefoxPath is an explicit Firefox binary; it overrides FIREFOX_PATH.
	FirefoxPath *string
	// ChromeVariant prefers the headless shell or the full Chrome build.
	ChromeVariant ChromeVariant
	// TextOnly loads no images or media (the text-only resource policy).
	TextOnly bool
	// FullRender loads everything (the full-render resource policy).
	FullRender bool
	// ResourcePolicy overrides TextOnly and FullRender.
	ResourcePolicy ResourcePolicy
	// StealthProfile is the fingerprint to present.
	StealthProfile StealthProfile
	// WSSCAFile is a CA bundle for a wss browser endpoint.
	WSSCAFile *string
	// WSSInsecure accepts an insecure certificate for a wss endpoint.
	WSSInsecure bool
	// NoSandbox renders --no-sandbox=true or =false when it is set, and
	// nothing when it is nil.
	NoSandbox *bool
	// AllowFile renders --allow-file=true or =false when it is set, and
	// nothing when it is nil.
	AllowFile *bool
	// AllowLinkLocal renders --allow-link-local=true or =false when it is set,
	// and nothing when it is nil. The MCP server refuses a link-local or cloud
	// metadata address unless this is set, because the instance metadata
	// service answers with the instance's credentials.
	AllowLinkLocal *bool
	// TreeFormat is the tree's rendering: text (default) or compact.
	TreeFormat TreeFormat
	// Verbose asks the CLI for diagnostic logs on stderr.
	Verbose bool
	// LogFormat is the shape of those logs: text (default) or json.
	LogFormat LogFormat
}

// RunOptions are the per-command process settings. No timeout and no output
// limit are applied beyond what the defaults say.
type RunOptions struct {
	// Cwd overrides the client's working directory for this command.
	Cwd string
	// Env is overlaid on the client's environment for this command.
	Env map[string]string
	// Timeout ends the command and reports a TimeoutError; 0 waits for ever.
	Timeout time.Duration
	// MaxOutputBytes caps standard output; the command is stopped once it
	// writes more. 0 selects DefaultMaxOutputBytes.
	MaxOutputBytes int
}

// SpawnOptions are the settings of a raw child process.
type SpawnOptions struct {
	RunOptions
	// Inherit attaches the child to this process's own standard streams
	// instead of giving it pipes.
	Inherit bool
}

// OutlineOptions are the opt-in structural outline the tree commands render.
type OutlineOptions struct {
	// Outline renders the outline instead of the whole tree.
	Outline bool
	// AutoOutlineTokens renders an outline once the tree passes this size.
	AutoOutlineTokens *int
	// Section renders one section of the outline.
	Section *string
	// Page starts at this line of the untruncated tree. It is the cursor a
	// paged report returns, and it reads the next page of the same tree.
	Page *int
}

// TreeOptions are the flags that shape a rendered tree, shared by Open and
// Dump.
type TreeOptions struct {
	OutlineOptions
	// Geometry renders the viewport geometry of each element.
	Geometry bool
	// MaxDepth limits how deep the tree is read.
	MaxDepth *int
	// Target renders one action id's subtree.
	Target *int
	// Out writes the tree to a file instead of standard output.
	Out *string
}

// OpenOptions configure one `open` command.
type OpenOptions struct {
	RunOptions
	TreeOptions
	// SessionID keeps the browser and its tab alive for later commands.
	SessionID *string
	// CDPURL drives an existing Chromium over the DevTools protocol.
	CDPURL *string
	// BidiURL drives an existing Firefox over WebDriver BiDi.
	BidiURL *string
	// UserDataDir is the browser profile directory to use.
	UserDataDir *string
}

// ActOptions configure one `act` command.
type ActOptions struct {
	RunOptions
	OutlineOptions
	// SessionID is the persistent session to act in. It is required.
	SessionID string
	// Action is the interaction to perform; the CLI's default is click.
	Action BrowserAction
	// Value is the text, key, or option the action needs.
	Value *string
}

// DumpOptions configure one `dump` command.
type DumpOptions struct {
	RunOptions
	TreeOptions
	// Format is the representation to extract; the CLI's default is markdown.
	Format DumpFormat
	// NoPrune keeps duplicate text the compressor would drop.
	NoPrune bool
	// Strict fails instead of reporting a partial extraction.
	Strict bool
	// MinWords drops blocks shorter than this.
	MinWords *int
}

// BenchOptions configure one `bench` command.
type BenchOptions struct {
	RunOptions
	// Geometry renders element geometry in the benchmark output.
	Geometry bool
}

// SetupOptions configure one `setup` command.
type SetupOptions struct {
	RunOptions
	// Force downloads the managed browser even when one is present.
	Force bool
	// Chrome is the Chromium build to install: shell (default) or full.
	Chrome *ChromeVariant
}

// DoctorOptions configure one `doctor` command.
type DoctorOptions struct {
	RunOptions
	// JSON renders the report as one JSON object.
	JSON bool
}

// StatsOptions configure one `stats` command.
type StatsOptions struct {
	RunOptions
	// Limit is how many metric records to aggregate.
	Limit *int
	// JSON renders the report as one JSON object.
	JSON bool
}

// UpdateOptions configure one `update` command.
type UpdateOptions struct {
	RunOptions
	// Check asks the release channel for the latest version without
	// replacing this client's binary. It is the only mode the client runs.
	Check bool
}

// CloseOptions configure one `close` command.
type CloseOptions struct {
	RunOptions
	// SessionID is the persistent session to stop. It is required.
	SessionID string
}

// MCPOptions configure the MCP server this client starts.
type MCPOptions struct {
	RunOptions
	// CDPURL drives an existing Chromium over the DevTools protocol.
	CDPURL *string
	// BidiURL drives an existing Firefox over WebDriver BiDi.
	BidiURL *string
	// UserDataDir is the browser profile directory to use.
	UserDataDir *string
	// StorageStateRoot confines the cookie and storage state files.
	StorageStateRoot *string
	// FileRoot confines uploads, downloads, and PDFs.
	FileRoot *string
}

// MCPClientOptions are the timeouts and framing limits of a managed MCP
// client, plus how it identifies itself to the server.
type MCPClientOptions struct {
	// RequestTimeout bounds one request; 0 selects 125 seconds, the native
	// server's own outer tools/call timeout plus a margin.
	RequestTimeout time.Duration
	// InitializeTimeout bounds the initialize handshake; 0 selects 20 seconds.
	InitializeTimeout time.Duration
	// ShutdownTimeout bounds how long the server may take to exit before it
	// is signalled; 0 selects 5 seconds.
	ShutdownTimeout time.Duration
	// MaxLineBytes caps one outgoing message; 0 selects 1 MiB.
	MaxLineBytes int
	// MaxResponseLineBytes caps one incoming message; 0 selects 64 MiB. A
	// server line past it fails the connection instead of being buffered.
	MaxResponseLineBytes int
	// ClientName is the implementation name sent in initialize.
	ClientName string
	// ClientVersion is the implementation version sent in initialize.
	ClientVersion string
	// ProtocolVersion is the revision to request. Empty selects the client's
	// own preference, 2025-06-18, and the SDK's latest only as a fallback.
	ProtocolVersion string
	// Logger receives the SDK's own diagnostics. nil discards them.
	Logger *slog.Logger
}

// Default MCP client settings.
const (
	DefaultRequestTimeout    = 125 * time.Second
	DefaultInitializeTimeout = 20 * time.Second
	DefaultShutdownTimeout   = 5 * time.Second
	DefaultMaxLineBytes      = 1 << 20
	DefaultMaxResponseLine   = 64 << 20
	defaultClientName        = "flashbrowse-go"
	// preferredProtocolVersion is the revision the pinned server negotiates.
	preferredProtocolVersion = "2025-06-18"
)

// validate refuses a negative setting, which withDefaults would otherwise
// replace with a default and hide: an unset value is 0, and a request that
// names minus one second is a caller that meant something else.
func (o MCPClientOptions) validate() error {
	negatives := []struct {
		name  string
		value time.Duration
	}{
		{"RequestTimeout", o.RequestTimeout},
		{"InitializeTimeout", o.InitializeTimeout},
		{"ShutdownTimeout", o.ShutdownTimeout},
	}
	for _, setting := range negatives {
		if setting.value < 0 {
			return fmt.Errorf("%s must not be negative", setting.name)
		}
	}
	if o.MaxLineBytes < 0 {
		return fmt.Errorf("MaxLineBytes must not be negative")
	}
	if o.MaxResponseLineBytes < 0 {
		return fmt.Errorf("MaxResponseLineBytes must not be negative")
	}
	return nil
}

func (o MCPClientOptions) withDefaults() MCPClientOptions {
	if o.RequestTimeout == 0 {
		o.RequestTimeout = DefaultRequestTimeout
	}
	if o.InitializeTimeout == 0 {
		o.InitializeTimeout = DefaultInitializeTimeout
	}
	if o.ShutdownTimeout == 0 {
		o.ShutdownTimeout = DefaultShutdownTimeout
	}
	if o.MaxLineBytes == 0 {
		o.MaxLineBytes = DefaultMaxLineBytes
	}
	if o.MaxResponseLineBytes == 0 {
		o.MaxResponseLineBytes = DefaultMaxResponseLine
	}
	if o.MaxResponseLineBytes < o.MaxLineBytes {
		o.MaxResponseLineBytes = o.MaxLineBytes
	}
	if o.ClientName == "" {
		o.ClientName = defaultClientName
	}
	if o.ProtocolVersion == "" {
		o.ProtocolVersion = preferredProtocolVersion
	}
	return o
}

// requireChoice refuses a value the binary would reject, before anything is
// spawned, naming every value it does accept.
func requireChoice[T ~string](field string, value T, allowed []string) (T, error) {
	if value == "" {
		return value, nil
	}
	for _, candidate := range allowed {
		if string(value) == candidate {
			return value, nil
		}
	}
	return value, fmt.Errorf(
		"%s must be one of %s; received %q",
		field, strings.Join(allowed, ", "), string(value),
	)
}
