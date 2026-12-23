package flashbrowse

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"
)

// updateHint explains why this client only checks for a native update.
const updateHint = "a Go-installed flashbrowse-go manages the native binary itself, " +
	"so `update` only checks the release channel: call update with UpdateOptions{Check: true}, " +
	"and upgrade the module to move to a newer native release"

// Client runs the flashbrowse command line for one executable, environment, and
// directory.
//
// A Client is safe for concurrent use. Every method that can block takes a
// context, and cancelling it ends the command it is blocking on.
type Client struct {
	options  ClientOptions
	resolver *resolver
}

// NewClient returns a client for the given options, or for the defaults when
// options is nil.
func NewClient(options *ClientOptions) *Client {
	settings := ClientOptions{}
	if options != nil {
		settings = *options
	}
	pin, err := LoadPin()
	if err != nil && settings.Pin == nil {
		// The pin is embedded in the binary; a failure here means the package
		// was built without it, which only resolution can report clearly.
		pin = &Pin{}
	}
	return &Client{options: settings, resolver: newResolver(settings, pin)}
}

// Options returns the options this client was built with.
func (c *Client) Options() ClientOptions { return c.options }

// Pin returns the native release this client drives.
func (c *Client) Pin() *Pin { return c.resolver.pin }

// ResolveBinary returns the executable a command would run, installing the
// pinned archive when nothing is installed.
func (c *Client) ResolveBinary(ctx context.Context) (string, error) {
	return c.resolver.resolve(ctx, "")
}

// EnsureBinary downloads, verifies, and installs the pinned native release for
// this platform, then returns the installed executable.
func (c *Client) EnsureBinary(ctx context.Context) (string, error) {
	return c.resolver.install(ctx)
}

// Open opens a URL and returns the rendered accessibility tree.
//
// A session id is tracked here as well as in the CLI: opening an id that is
// already open in this process fails rather than fighting over the browser.
func (c *Client) Open(ctx context.Context, url string, options *OpenOptions) (string, error) {
	settings := OpenOptions{}
	if options != nil {
		settings = *options
	}
	args := openArgs(url, &settings)

	sessionID := ""
	if settings.SessionID != nil {
		sessionID = *settings.SessionID
	}
	if sessionID == "" {
		return c.run(ctx, args, settings.RunOptions)
	}
	env := c.resolver.childEnvMap(settings.Env)
	cwd := settings.Cwd
	if cwd == "" {
		cwd = c.options.Cwd
	}
	sessionPath := persistentSessionPath(sessionID, env, cwd)
	if sessionPath == "" {
		return c.run(ctx, args, settings.RunOptions)
	}

	existing := sessionReservation(sessionPath)
	if existing == "opening" {
		return "", newSessionError(fmt.Sprintf("session %q is already opening in this process", sessionID))
	}
	reserveSession(sessionPath, "opening")

	lock, err := acquireSessionLock(sessionPath)
	if err != nil {
		releaseSession(sessionPath)
		return "", err
	}
	defer lock.releaseLock()

	record, recordErr := readSessionRecord(sessionPath)
	if recordErr != nil {
		restoreReservation(sessionPath, existing)
		return "", recordErr
	}
	if sessionRecordLive(record) {
		restoreReservation(sessionPath, existing)
		if existing == "open" {
			return "", newSessionError(fmt.Sprintf("session %q is already open in this process", sessionID))
		}
		return "", newSessionError(fmt.Sprintf("session %q already exists. Close it before opening it again", sessionID))
	}

	output, runErr := c.run(ctx, args, settings.RunOptions)
	if runErr != nil {
		// Close the attached tab first, while the endpoint still answers, then
		// remove the record. Both are best effort: the error being reported is
		// the one that failed the open.
		_ = closeAttachedTarget(sessionPath, time.Second)
		_, _ = c.run(ctx, closeArgs(sessionID), RunOptions{
			Cwd:            settings.Cwd,
			Env:            settings.Env,
			Timeout:        time.Second,
			MaxOutputBytes: 4096,
		})
		if sessionFileExists(sessionPath) {
			reserveSession(sessionPath, "open")
		} else {
			releaseSession(sessionPath)
		}
		return "", runErr
	}
	reserveSession(sessionPath, "open")
	return output, nil
}

// restoreReservation puts the reservation table back the way it was before a
// failed open, or clears it.
func restoreReservation(sessionPath, previous string) {
	if previous == "open" {
		reserveSession(sessionPath, "open")
		return
	}
	releaseSession(sessionPath)
}

// Act performs one action in a persistent session and returns the refreshed
// tree.
func (c *Client) Act(ctx context.Context, actionID int, options *ActOptions) (string, error) {
	settings := ActOptions{}
	if options != nil {
		settings = *options
	}
	if settings.SessionID == "" {
		return "", fmt.Errorf("act requires a session id")
	}
	args, err := actArgs(actionID, &settings)
	if err != nil {
		return "", err
	}
	return c.run(ctx, args, settings.RunOptions)
}

// Dump extracts one of the representations the CLI publishes for a URL.
func (c *Client) Dump(ctx context.Context, url string, options *DumpOptions) (string, error) {
	settings := DumpOptions{}
	if options != nil {
		settings = *options
	}
	args, err := dumpArgs(url, &settings)
	if err != nil {
		return "", err
	}
	return c.run(ctx, args, settings.RunOptions)
}

// Bench runs the token and latency benchmark against the given URLs.
func (c *Client) Bench(ctx context.Context, urls []string, options *BenchOptions) (string, error) {
	settings := BenchOptions{}
	if options != nil {
		settings = *options
	}
	return c.run(ctx, benchArgs(urls, &settings), settings.RunOptions)
}

// Setup downloads a managed Chrome for Testing.
func (c *Client) Setup(ctx context.Context, options *SetupOptions) (string, error) {
	settings := SetupOptions{}
	if options != nil {
		settings = *options
	}
	args, err := setupArgs(&settings)
	if err != nil {
		return "", err
	}
	return c.run(ctx, args, settings.RunOptions)
}

// Doctor diagnoses the environment.
func (c *Client) Doctor(ctx context.Context, options *DoctorOptions) (string, error) {
	settings := DoctorOptions{}
	if options != nil {
		settings = *options
	}
	return c.run(ctx, doctorArgs(&settings), settings.RunOptions)
}

// Stats reads the aggregated metrics.
func (c *Client) Stats(ctx context.Context, options *StatsOptions) (string, error) {
	settings := StatsOptions{}
	if options != nil {
		settings = *options
	}
	return c.run(ctx, statsArgs(&settings), settings.RunOptions)
}

// Update checks the native release channel.
//
// A client that installed the binary owns it, so a self update would replace it
// with a copy the Go module does not know about. Only the check is forwarded.
func (c *Client) Update(ctx context.Context, options *UpdateOptions) (string, error) {
	settings := UpdateOptions{}
	if options != nil {
		settings = *options
	}
	if !settings.Check {
		failure := newError(updateHint)
		failure.Command = []string{"update"}
		failure.BinaryPath = c.options.BinaryPath
		if failure.BinaryPath == "" {
			failure.BinaryPath = executableName(c.resolver.osName)
		}
		return "", failure
	}
	return c.run(ctx, []string{"update", "--check"}, settings.RunOptions)
}

// Close stops a persistent session: it closes the tab an attached session
// points at, then asks the CLI to close the session and remove its record.
func (c *Client) Close(ctx context.Context, options *CloseOptions) (string, error) {
	settings := CloseOptions{}
	if options != nil {
		settings = *options
	}
	if settings.SessionID == "" {
		return "", fmt.Errorf("close requires a session id")
	}
	args := closeArgs(settings.SessionID)
	env := c.resolver.childEnvMap(settings.Env)
	cwd := settings.Cwd
	if cwd == "" {
		cwd = c.options.Cwd
	}
	sessionPath := persistentSessionPath(settings.SessionID, env, cwd)
	if sessionPath == "" {
		return c.run(ctx, args, settings.RunOptions)
	}
	if sessionReservation(sessionPath) == "opening" {
		return "", newSessionError(fmt.Sprintf(
			"session %q is opening or closing in this process", settings.SessionID,
		))
	}
	reserveSession(sessionPath, "opening")
	lock, err := acquireSessionLock(sessionPath)
	if err != nil {
		releaseSession(sessionPath)
		return "", err
	}
	defer lock.releaseLock()

	targetFailure := closeAttachedTarget(sessionPath, 0)
	output, runErr := c.run(ctx, args, settings.RunOptions)
	if sessionFileExists(sessionPath) {
		reserveSession(sessionPath, "open")
	} else {
		releaseSession(sessionPath)
	}
	if runErr != nil {
		return "", runErr
	}
	if targetFailure != nil {
		return "", targetFailure
	}
	return output, nil
}

// StartMCP starts the MCP server with piped standard streams, for a caller
// that wants to speak the protocol itself.
func (c *Client) StartMCP(ctx context.Context, options *MCPOptions) (*ChildProcess, error) {
	settings := MCPOptions{}
	if options != nil {
		settings = *options
	}
	return c.Spawn(ctx, mcpArgs(&settings), &SpawnOptions{RunOptions: settings.RunOptions})
}

// newToken is a random lock token.
func newToken() string {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buffer)
}
