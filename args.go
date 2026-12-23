package flashbrowse

import (
	"fmt"
	"strconv"
)

// appendValue appends a flag and its value, joining them when the value could
// read as a flag itself: an empty value, or one that starts with "-".
func appendValue(args []string, flag string, value *string) []string {
	if value == nil {
		return args
	}
	if *value == "" || (*value)[0] == '-' {
		return append(args, flag+"="+*value)
	}
	return append(args, flag, *value)
}

// appendInt appends an integer flag and its value.
func appendInt(args []string, flag string, value *int) []string {
	if value == nil {
		return args
	}
	return appendSafeValue(args, flag, strconv.Itoa(*value))
}

// appendSafeValue appends a rendered value that cannot start with "-".
func appendSafeValue(args []string, flag, value string) []string {
	if value == "" || value[0] == '-' {
		return append(args, flag+"="+value)
	}
	return append(args, flag, value)
}

// appendChoice appends a flag whose value the binary constrains to a set.
func appendChoice[T ~string](args []string, flag string, value T, allowed []string) ([]string, error) {
	checked, err := requireChoice(flag, value, allowed)
	if err != nil {
		return args, err
	}
	if checked == "" {
		return args, nil
	}
	return appendSafeValue(args, flag, string(checked)), nil
}

// globalArgs renders the flags that go before the command word.
func (o *ClientOptions) globalArgs() ([]string, error) {
	if o.TextOnly && o.FullRender {
		// The native parser refuses the pair rather than picking one, so this
		// is refused here too, before a child exists to answer with exit 2.
		return nil, fmt.Errorf(
			"the TextOnly and FullRender settings cannot both be set; drop one, or choose the policy with ResourcePolicy",
		)
	}
	args := make([]string, 0, 16)
	var err error
	if args, err = appendChoice(args, "--engine", o.Engine, engines); err != nil {
		return nil, err
	}
	args = appendValue(args, "--chrome-path", o.ChromePath)
	args = appendValue(args, "--firefox-path", o.FirefoxPath)
	if args, err = appendChoice(args, "--chrome-variant", o.ChromeVariant, chromeVariants); err != nil {
		return nil, err
	}
	if args, err = appendChoice(args, "--resource-policy", o.ResourcePolicy, resourcePolicies); err != nil {
		return nil, err
	}
	args = appendValue(args, "--wss-ca-file", o.WSSCAFile)
	if o.WSSInsecure {
		args = append(args, "--wss-insecure")
	}
	if o.TextOnly {
		args = append(args, "--text-only")
	}
	if o.FullRender {
		args = append(args, "--full-render")
	}
	if args, err = appendChoice(args, "--stealth-profile", o.StealthProfile, stealthProfiles); err != nil {
		return nil, err
	}
	// An explicit boolean only reaches the browser in the joined form, so the
	// value is always spelled out: --no-sandbox=false keeps the sandbox on.
	if o.NoSandbox != nil {
		args = append(args, "--no-sandbox="+strconv.FormatBool(*o.NoSandbox))
	}
	if o.AllowFile != nil {
		args = append(args, "--allow-file="+strconv.FormatBool(*o.AllowFile))
	}
	if o.AllowLinkLocal != nil {
		args = append(args, "--allow-link-local="+strconv.FormatBool(*o.AllowLinkLocal))
	}
	if args, err = appendChoice(args, "--tree-format", o.TreeFormat, treeFormats); err != nil {
		return nil, err
	}
	if o.Verbose {
		args = append(args, "--verbose")
	}
	if args, err = appendChoice(args, "--log-format", o.LogFormat, logFormats); err != nil {
		return nil, err
	}
	return args, nil
}

// treeArgs renders the flags that shape a rendered tree.
func (o *TreeOptions) treeArgs() []string {
	args := make([]string, 0, 8)
	if o.Geometry {
		args = append(args, "--geometry")
	}
	args = appendInt(args, "--max-depth", o.MaxDepth)
	args = appendInt(args, "--target", o.Target)
	args = appendValue(args, "--out", o.Out)
	args = appendInt(args, "--auto-outline-tokens", o.AutoOutlineTokens)
	args = appendValue(args, "--section", o.Section)
	args = appendInt(args, "--page", o.Page)
	if o.Outline {
		args = append(args, "--outline")
	}
	return args
}

// outlineArgs renders the flags an act can accept.
func (o *OutlineOptions) outlineArgs() []string {
	args := appendInt(nil, "--auto-outline-tokens", o.AutoOutlineTokens)
	args = appendValue(args, "--section", o.Section)
	args = appendInt(args, "--page", o.Page)
	if o.Outline {
		args = append(args, "--outline")
	}
	return args
}

// openArgs renders one `open` command.
func openArgs(url string, o *OpenOptions) []string {
	args := []string{"open", url}
	args = appendValue(args, "--session-id", o.SessionID)
	args = appendValue(args, "--cdp-url", o.CDPURL)
	args = appendValue(args, "--bidi-url", o.BidiURL)
	args = appendValue(args, "--user-data-dir", o.UserDataDir)
	return append(args, o.treeArgs()...)
}

// actArgs renders one `act` command.
func actArgs(actionID int, o *ActOptions) ([]string, error) {
	action, err := requireChoice("action", o.Action, browserActions)
	if err != nil {
		return nil, err
	}
	args := []string{"act", strconv.Itoa(actionID)}
	args = appendSafeValue(args, "--session-id", o.SessionID)
	if action != "" {
		args = appendSafeValue(args, "--action", string(action))
	}
	args = appendValue(args, "--value", o.Value)
	return append(args, o.outlineArgs()...), nil
}

// dumpArgs renders one `dump` command.
func dumpArgs(url string, o *DumpOptions) ([]string, error) {
	format, err := requireChoice("format", o.Format, dumpFormats)
	if err != nil {
		return nil, err
	}
	args := []string{"dump", url}
	if format != "" {
		args = appendSafeValue(args, "--format", string(format))
	}
	args = appendInt(args, "--min-words", o.MinWords)
	if o.NoPrune {
		args = append(args, "--no-prune")
	}
	if o.Strict {
		args = append(args, "--strict")
	}
	return append(args, o.treeArgs()...), nil
}

// benchArgs renders one `bench` command.
func benchArgs(urls []string, o *BenchOptions) []string {
	args := append([]string{"bench"}, urls...)
	if o.Geometry {
		args = append(args, "--geometry")
	}
	return args
}

// setupArgs renders one `setup` command.
func setupArgs(o *SetupOptions) ([]string, error) {
	args := []string{"setup"}
	if o.Chrome != nil {
		choice, err := requireChoice("chrome", *o.Chrome, chromeVariants)
		if err != nil {
			return nil, err
		}
		args = appendSafeValue(args, "--chrome", string(choice))
	}
	if o.Force {
		args = append(args, "--force")
	}
	return args, nil
}

// doctorArgs renders one `doctor` command.
func doctorArgs(o *DoctorOptions) []string {
	args := []string{"doctor"}
	if o.JSON {
		args = append(args, "--json")
	}
	return args
}

// statsArgs renders one `stats` command.
func statsArgs(o *StatsOptions) []string {
	args := appendInt([]string{"stats"}, "--limit", o.Limit)
	if o.JSON {
		args = append(args, "--json")
	}
	return args
}

// closeArgs renders one `close` command.
func closeArgs(sessionID string) []string {
	args := []string{"close"}
	return appendSafeValue(args, "--session-id", sessionID)
}

// mcpArgs renders one `mcp` command.
func mcpArgs(o *MCPOptions) []string {
	args := []string{"mcp"}
	args = appendValue(args, "--cdp-url", o.CDPURL)
	args = appendValue(args, "--bidi-url", o.BidiURL)
	args = appendValue(args, "--user-data-dir", o.UserDataDir)
	args = appendValue(args, "--storage-state-root", o.StorageStateRoot)
	args = appendValue(args, "--file-root", o.FileRoot)
	return args
}
