package flashbrowse

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Session bookkeeping, mirroring what the native CLI writes.
const (
	// supportedSessionSchema is the newest record shape this client reads.
	supportedSessionSchema = 4
	// lockStaleAfter is how long a lock file may go un-restamped before it is
	// treated as abandoned.
	lockStaleAfter = 30 * time.Second
	// lockHeartbeat is how often a held lock is restamped.
	lockHeartbeat = 5 * time.Second
	// attachedCloseTimeout bounds the DevTools request that closes an
	// attached session's tab.
	attachedCloseTimeout = 5 * time.Second
)

// sessionRecord is the JSON record a --session-id leaves behind.
type sessionRecord struct {
	Schema       int    `json:"schema"`
	Engine       string `json:"engine"`
	PID          int    `json:"pid"`
	BrowserWSURL string `json:"browser_ws_url"`
	TargetID     string `json:"target_id"`
}

// reservations tracks which session ids this process is opening or has open,
// so two clients in one program cannot claim the same id at once.
var reservations = struct {
	sync.Mutex
	states map[string]string
}{states: map[string]string{}}

func reserveSession(path, state string) {
	reservations.Lock()
	defer reservations.Unlock()
	reservations.states[path] = state
}

func releaseSession(path string) {
	reservations.Lock()
	defer reservations.Unlock()
	delete(reservations.states, path)
}

func sessionReservation(path string) string {
	reservations.Lock()
	defer reservations.Unlock()
	return reservations.states[path]
}

// sessionsRoot is the directory the CLI keeps session records in.
func sessionsRoot(env map[string]string) string {
	if runtime.GOOS == "windows" {
		base := env["LOCALAPPDATA"]
		if base == "" {
			base = filepath.Join(homeDir(env), "AppData", "Local")
		}
		return filepath.Join(base, "flashbrowse")
	}
	base := env["XDG_CACHE_HOME"]
	if base == "" {
		base = filepath.Join(homeDir(env), ".cache")
	}
	return filepath.Join(base, "flashbrowse")
}

// persistentSessionPath is the record path for a session id, or "" when the id
// is not one the CLI accepts and therefore one this client does not manage.
func persistentSessionPath(sessionID string, env map[string]string, cwd string) string {
	if !validSessionID(sessionID) {
		return ""
	}
	root := sessionsRoot(env)
	if !filepath.IsAbs(root) {
		if cwd == "" {
			if directory, err := os.Getwd(); err == nil {
				cwd = directory
			}
		}
		root = filepath.Join(cwd, root)
	}
	base := filepath.Join(root, "sessions", sessionID+".json")
	if absolute, err := filepath.Abs(base); err == nil {
		return absolute
	}
	return filepath.Clean(base)
}

// validSessionID reports whether the CLI would manage an id: 1 to 64 ASCII
// letters, digits, underscores, or hyphens.
func validSessionID(sessionID string) bool {
	if sessionID == "" || len(sessionID) > 64 {
		return false
	}
	for _, character := range sessionID {
		switch {
		case character >= 'a' && character <= 'z':
		case character >= 'A' && character <= 'Z':
		case character >= '0' && character <= '9':
		case character == '_' || character == '-':
		default:
			return false
		}
	}
	return true
}

// readSessionRecord reads a session record, or nil when there is none. A record
// that exists but cannot be read is an error, not an absent session.
func readSessionRecord(path string) (*sessionRecord, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, newSessionError(fmt.Sprintf("could not read the persistent session file %s: %v", path, err))
	}
	var record sessionRecord
	if err := json.Unmarshal(contents, &record); err != nil {
		return nil, newSessionError(fmt.Sprintf(
			"could not read the persistent session file %s. Remove it to continue.", path,
		))
	}
	return &record, nil
}

func sessionFileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// processAlive reports whether a pid exists and could be signalled.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = process.Signal(syscall.Signal(0))
	if err == nil {
		return true
	}
	return errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EPERM)
}

// processStartTime is the process's start time as /proc reports it, which
// tells a live process from a recycled pid.
func processStartTime(pid int) string {
	if runtime.GOOS != "linux" || pid <= 0 {
		return ""
	}
	contents, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return ""
	}
	stat := string(contents)
	end := strings.LastIndexByte(stat, ')')
	if end < 0 {
		return ""
	}
	fields := strings.Fields(stat[end+1:])
	if len(fields) < 20 {
		return ""
	}
	field := fields[19]
	if _, err := strconv.Atoi(field); err != nil {
		return ""
	}
	return field
}

// pidBelongsToBrowser reports whether a live pid is the browser a record names,
// so a recycled pid is not mistaken for a running session.
func pidBelongsToBrowser(pid int, engine string) bool {
	command, ok := commandOfProcess(pid)
	if !ok {
		// A platform with no portable process-name probe: a live pid is the
		// best evidence available, and the native CLI answers the same way.
		return runtime.GOOS == "windows"
	}
	return commandMatchesEngine(command, engine)
}

func commandMatchesEngine(command, engine string) bool {
	lowered := strings.ToLower(command)
	if engine == "firefox" {
		return strings.Contains(lowered, "firefox")
	}
	return strings.Contains(lowered, "chrome") || strings.Contains(lowered, "chromium")
}

func commandOfProcess(pid int) (string, bool) {
	switch runtime.GOOS {
	case "linux":
		contents, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
		if err != nil {
			return "", false
		}
		return strings.ReplaceAll(string(contents), "\x00", " "), true
	case "darwin":
		output, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "comm=").Output()
		if err != nil {
			return "", false
		}
		return string(output), true
	default:
		return "", false
	}
}

// sessionRecordLive reports whether a record names a session that is still
// running. Tests replace it, as the Python suite does.
var sessionRecordLive = func(record *sessionRecord) bool {
	if record == nil || record.PID <= 0 {
		return false
	}
	if !processAlive(record.PID) {
		return false
	}
	engine := "chrome"
	if record.Engine == "firefox" {
		engine = "firefox"
	}
	return pidBelongsToBrowser(record.PID, engine)
}

// sessionLock is an exclusive open lock for one session id.
type sessionLock struct {
	path    string
	token   string
	stop    chan struct{}
	release sync.Once
}

// acquireSessionLock takes the lock for a session id, stealing one whose owner
// is gone.
func acquireSessionLock(sessionPath string) (*sessionLock, error) {
	lockPath := sessionPath + ".open.lock"
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		return nil, newSessionError(fmt.Sprintf("could not create the session lock directory: %v", err))
	}
	startTime := processStartTime(os.Getpid())
	for attempt := 0; attempt < 8; attempt++ {
		token := newToken()
		handle, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			payload, _ := json.Marshal(map[string]any{
				"pid": os.Getpid(), "token": token, "startTime": startTime,
			})
			if _, writeErr := handle.Write(payload); writeErr != nil {
				handle.Close()
				_ = os.Remove(lockPath)
				return nil, newSessionError(fmt.Sprintf("could not write the session lock %s: %v", lockPath, writeErr))
			}
			handle.Close()
			lock := &sessionLock{path: lockPath, token: token, stop: make(chan struct{})}
			go lock.restamp()
			return lock, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, newSessionError(fmt.Sprintf("could not create the session lock %s: %v", lockPath, err))
		}
		existing := readLockRecord(lockPath)
		if existing != nil {
			if lockHeld(lockPath, existing) {
				return nil, newSessionError("a persistent session with this ID is opening in another process")
			}
		} else if lockFresh(lockPath) {
			return nil, newSessionError("a persistent session with this ID is opening in another process")
		}
		stale := lockPath + ".stale-" + newToken()
		if err := os.Rename(lockPath, stale); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, newSessionError(fmt.Sprintf("could not steal the stale session lock %s: %v", lockPath, err))
		}
		_ = os.Remove(stale)
	}
	return nil, newSessionError("a persistent session with this ID is opening in another process")
}

// release drops the lock, but only while this holder still owns it.
func (l *sessionLock) releaseLock() {
	l.release.Do(func() {
		close(l.stop)
		record := readLockRecord(l.path)
		if record != nil && record.Token == l.token {
			_ = os.Remove(l.path)
		}
	})
}

func (l *sessionLock) restamp() {
	ticker := time.NewTicker(lockHeartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-l.stop:
			return
		case <-ticker.C:
			record := readLockRecord(l.path)
			if record == nil || record.Token != l.token {
				return
			}
			now := time.Now()
			_ = os.Chtimes(l.path, now, now)
		}
	}
}

type lockRecord struct {
	PID       int    `json:"pid"`
	Token     string `json:"token"`
	StartTime string `json:"startTime"`
}

func readLockRecord(lockPath string) *lockRecord {
	contents, err := os.ReadFile(lockPath)
	if err != nil {
		return nil
	}
	var record lockRecord
	if err := json.Unmarshal(contents, &record); err != nil {
		// A new lock file is visible before its owner finishes writing it.
		return nil
	}
	if record.PID <= 0 {
		return nil
	}
	return &record
}

func lockFresh(lockPath string) bool {
	info, err := os.Stat(lockPath)
	if err != nil {
		return false
	}
	return time.Since(info.ModTime()) < lockStaleAfter
}

func lockHeld(lockPath string, record *lockRecord) bool {
	if !processAlive(record.PID) {
		return false
	}
	recorded := record.StartTime
	actual := processStartTime(record.PID)
	if recorded != "" && actual != "" {
		return recorded == actual
	}
	return lockFresh(lockPath)
}

// closeAttachedTarget closes the tab of an attached session over Chrome's
// DevTools HTTP endpoint.
//
// The native `close` removes the record of an attached session but cannot end
// the tab it points at, so the client does it while the endpoint still answers.
func closeAttachedTarget(sessionPath string, timeout time.Duration) error {
	record, err := readSessionRecord(sessionPath)
	if err != nil || record == nil {
		return nil
	}
	if record.Schema > supportedSessionSchema {
		return nil
	}
	if record.PID != 0 {
		return nil
	}
	if record.Engine != "" && record.Engine != "chrome" && record.Engine != "chromium" {
		return nil
	}
	if record.BrowserWSURL == "" || record.TargetID == "" {
		return newSessionError("the persistent session is attached to a browser, but its target details are missing")
	}
	base := devtoolsHTTPBase(record.BrowserWSURL)
	if base == "" {
		return nil
	}
	if timeout <= 0 {
		timeout = attachedCloseTimeout
	}
	client := &http.Client{Timeout: timeout}
	response, err := client.Get(base + "/json/close/" + url.PathEscape(record.TargetID))
	if err != nil {
		return newSessionError(fmt.Sprintf("could not connect to the attached browser to close its tab: %v", err))
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
	if response.StatusCode == http.StatusNotFound || strings.Contains(strings.ToLower(string(body)), "no target with given id") {
		return nil
	}
	if response.StatusCode != http.StatusOK {
		return newSessionError(fmt.Sprintf("could not close attached browser tab: HTTP %d", response.StatusCode))
	}
	return nil
}

// devtoolsHTTPBase is the loopback HTTP endpoint that serves the same browser,
// when the websocket URL names one.
func devtoolsHTTPBase(wsURL string) string {
	parsed, err := url.Parse(wsURL)
	if err != nil || parsed.Scheme != "ws" {
		return ""
	}
	host := parsed.Hostname()
	switch host {
	case "127.0.0.1", "localhost", "::1":
	default:
		return ""
	}
	port := parsed.Port()
	if port == "" {
		port = "80"
	}
	return "http://" + net.JoinHostPort(host, port)
}
