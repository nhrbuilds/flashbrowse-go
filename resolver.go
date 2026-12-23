package flashbrowse

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Resolution defaults and limits.
const (
	// DefaultDownloadTimeout bounds one archive download.
	DefaultDownloadTimeout = 120 * time.Second
	downloadChunk          = 256 << 10
	userAgent              = "flashbrowse-go"
	cacheEnv               = "FLASHBROWSE_GO_CACHE"
	downloadBaseEnv        = "FLASHBROWSE_DOWNLOAD_BASE_URL"
)

// javascriptShims are the first bytes of a package-manager JavaScript wrapper,
// which must never be run as if it were the native executable.
var javascriptShims = [][]byte{
	[]byte("#!/usr/bin/env node"),
	[]byte("#!/usr/bin/node"),
	[]byte("@echo off"),
	[]byte("@ECHO off"),
}

// resolver finds, verifies, and if necessary downloads the native executable.
//
// Resolution order, mirroring the npm wrapper with a download in place of the
// per-platform packages:
//
//  1. the configured path, or FLASHBROWSE_BIN;
//  2. a managed copy in the cache, re-hashed against the pin;
//  3. flashbrowse on PATH, skipping an npm JavaScript shim;
//  4. the pinned archive for this platform, downloaded, verified, extracted,
//     and verified again.
type resolver struct {
	options   ClientOptions
	env       map[string]string
	pin       *Pin
	osName    string
	arch      string
	glibc     func() (string, glibcState)
	transport *http.Client
}

func newResolver(options ClientOptions, pin *Pin) *resolver {
	name, arch := hostOS, hostArch
	if options.Pin != nil {
		pin = options.Pin
	}
	return &resolver{
		options: options,
		env:     mergeEnv(os.Environ(), options.Env),
		pin:     pin,
		osName:  name,
		arch:    arch,
		glibc:   detectGlibc,
	}
}

// mergeEnv overlays extra onto base, keyed by name.
func mergeEnv(base []string, extra map[string]string) map[string]string {
	merged := make(map[string]string, len(base)+len(extra))
	for _, entry := range base {
		if index := strings.IndexByte(entry, '='); index > 0 {
			merged[entry[:index]] = entry[index+1:]
		}
	}
	for name, value := range extra {
		merged[name] = value
	}
	return merged
}

// childEnv is the merged environment as the list a child process expects.
func (r *resolver) childEnv(overlay map[string]string) []string {
	return envList(r.childEnvMap(overlay))
}

// childEnvMap is the environment a command runs in: this process's, then the
// client's, then the call's.
func (r *resolver) childEnvMap(overlay map[string]string) map[string]string {
	if len(overlay) == 0 {
		return r.env
	}
	return mergeEnv(envList(r.env), overlay)
}

// envList renders an environment map as sorted "NAME=value" entries, so two
// runs of the same command produce the same environment order.
func envList(env map[string]string) []string {
	names := make([]string, 0, len(env))
	for name := range env {
		names = append(names, name)
	}
	sort.Strings(names)
	list := make([]string, 0, len(names))
	for _, name := range names {
		list = append(list, name+"="+env[name])
	}
	return list
}

// workDir is the base relative paths are resolved against.
func (r *resolver) workDir() string {
	if r.options.Cwd != "" {
		return r.options.Cwd
	}
	directory, err := os.Getwd()
	if err != nil {
		return "."
	}
	return directory
}

// configuredPath is the executable the caller named, if any.
func (r *resolver) configuredPath() string {
	if r.options.BinaryPath != "" {
		return r.options.BinaryPath
	}
	return r.env["FLASHBROWSE_BIN"]
}

// resolve returns the executable to run, verifying a managed copy first and
// installing the pinned archive when nothing is installed.
// baseDir is the directory a relative path is resolved against for one call:
// the directory the command runs in when the caller named one, and the client's
// own otherwise.
func (r *resolver) baseDir(baseDir string) string {
	if baseDir != "" {
		return baseDir
	}
	return r.workDir()
}

func (r *resolver) resolve(ctx context.Context, baseDir string) (string, error) {
	if configured := r.configuredPath(); configured != "" {
		if strings.ContainsRune(configured, os.PathSeparator) || filepath.IsAbs(configured) {
			if !filepath.IsAbs(configured) {
				configured = filepath.Join(r.baseDir(baseDir), configured)
			}
			return filepath.Clean(configured), nil
		}
		// A bare name belongs to the environment the client documents, so it
		// is looked for on the child's PATH. exec.Command would otherwise
		// search this process's PATH, which is not the same environment.
		if found := r.onClientPath(configured); found != "" {
			return found, nil
		}
		return configured, nil
	}
	cached, err := r.cachedBinary()
	if err != nil {
		return "", err
	}
	if cached != "" {
		return cached, nil
	}
	found, err := r.findOnPath()
	if err != nil {
		return "", err
	}
	if found != "" {
		return found, nil
	}
	return r.install(ctx)
}

// cacheRoot is where managed binaries live.
func (r *resolver) cacheRoot() string {
	if r.options.CacheDir != "" {
		return r.options.CacheDir
	}
	if explicit := r.env[cacheEnv]; explicit != "" {
		return explicit
	}
	if r.osName == "windows" {
		base := r.env["LOCALAPPDATA"]
		if base == "" {
			base = filepath.Join(homeDir(r.env), "AppData", "Local")
		}
		return filepath.Join(base, "flashbrowse-go")
	}
	base := r.env["XDG_CACHE_HOME"]
	if base == "" {
		base = filepath.Join(homeDir(r.env), ".cache")
	}
	return filepath.Join(base, "flashbrowse-go")
}

// homeDir is the user's home directory, as a child's environment reports it.
func homeDir(env map[string]string) string {
	if home := env["HOME"]; home != "" {
		return home
	}
	if profile := env["USERPROFILE"]; profile != "" {
		return profile
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return home
}

// installRoot is the directory holding the pinned executable for this platform.
func (r *resolver) installRoot(asset *Asset) string {
	return filepath.Join(r.cacheRoot(), r.pin.Tag, asset.OS+"-"+asset.Arch)
}

// target refuses a platform the pin cannot serve, naming the os and the arch.
func (r *resolver) target() error {
	if r.osName == "linux" {
		if _, state := r.glibc(); state == glibcAbsent {
			failure := newBinaryError(fmt.Sprintf(
				"the pinned release %s publishes no archive this host can run: %s/%s links against glibc, "+
					"and this host does not use glibc. Set ClientOptions.BinaryPath or FLASHBROWSE_BIN to a compatible executable.",
				r.pin.Tag, r.osName, r.arch,
			))
			failure.BinaryPath = executableName(r.osName)
			return failure
		}
	}
	return nil
}

// cachedBinary is the verified managed copy, or "" when it is missing or does
// not match the pin. A copy that does not match is removed, never run.
func (r *resolver) cachedBinary() (string, error) {
	if err := r.target(); err != nil {
		return "", nil //nolint:nilerr // a cache miss is not a failure; the caller tries the next step.
	}
	asset := r.pin.AssetFor(r.osName, r.arch)
	if asset == nil {
		return "", nil
	}
	candidate := filepath.Join(r.installRoot(asset), asset.Executable)
	info, statErr := os.Stat(candidate)
	if statErr != nil || info.IsDir() {
		return "", nil //nolint:nilerr // a missing or non-file copy is not a cache hit.
	}
	digest, err := fileSHA256(candidate)
	if err != nil {
		return "", nil //nolint:nilerr // an unreadable copy is not a cache hit.
	}
	if digest == asset.BinarySHA256 {
		r.makeExecutable(candidate)
		return candidate, nil
	}
	if err := os.Remove(candidate); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", &DependencyError{Failure{Message: fmt.Sprintf(
			"the cached flashbrowse executable %s does not match the pin and could not be replaced: %v", candidate, err,
		)}}
	}
	return "", nil
}

// onClientPath resolves a bare executable name against the PATH every command
// runs with, which is the client's environment overlaid on this process's.
//
// A binary named on the command line is resolved by the process that spawns
// it against its own PATH, and ClientOptions.Env is the environment the client
// documents for every command, so a bare name has to be looked up there first.
// The name is returned as written when it is nowhere on that PATH, so the
// spawn error still names the executable the caller asked for.
func (r *resolver) onClientPath(name string) string {
	names := []string{name}
	if r.osName == "windows" {
		names = append(names, name+".exe", name+".bat")
	}
	for _, directory := range strings.Split(r.env["PATH"], string(os.PathListSeparator)) {
		if directory == "" {
			continue
		}
		if !filepath.IsAbs(directory) {
			directory = filepath.Join(r.workDir(), directory)
		}
		for _, candidate := range names {
			full := filepath.Join(directory, candidate)
			info, err := os.Stat(full)
			if err != nil || info.IsDir() {
				continue
			}
			if r.osName != "windows" && info.Mode().Perm()&0o111 == 0 {
				continue
			}
			return full
		}
	}
	return ""
}

// findOnPath looks for the real executable on PATH, and refuses a JavaScript
// shim rather than spawning one.
func (r *resolver) findOnPath() (string, error) {
	names := []string{"flashbrowse"}
	if r.osName == "windows" {
		names = []string{"flashbrowse.exe", "flashbrowse.bat", "flashbrowse"}
	}
	sawShim := false
	for _, directory := range strings.Split(r.env["PATH"], string(os.PathListSeparator)) {
		if directory == "" {
			continue
		}
		if !filepath.IsAbs(directory) {
			directory = filepath.Join(r.workDir(), directory)
		}
		for _, name := range names {
			candidate := filepath.Join(directory, name)
			info, err := os.Stat(candidate)
			if err != nil || info.IsDir() {
				continue
			}
			if r.osName != "windows" && info.Mode().Perm()&0o111 == 0 {
				continue
			}
			if isJavaScriptShim(candidate) {
				sawShim = true
				continue
			}
			resolved, err := filepath.Abs(candidate)
			if err != nil {
				//nolint:nilerr // an unresolvable relative path is still usable as written.
				return filepath.Clean(candidate), nil
			}
			return resolved, nil
		}
	}
	if sawShim {
		failure := &BinaryError{Failure{Message: "the flashbrowse command on PATH is an npm JavaScript shim. " +
			"Install the platform package, or set ClientOptions.BinaryPath or FLASHBROWSE_BIN to the native executable"}}
		failure.BinaryPath = "flashbrowse"
		return "", failure
	}
	return "", nil
}

// isJavaScriptShim reports whether a file starts with a package-manager
// wrapper's shebang or batch preamble.
func isJavaScriptShim(candidate string) bool {
	file, err := os.Open(candidate)
	if err != nil {
		return false
	}
	defer file.Close()
	prefix := make([]byte, 256)
	read, err := io.ReadFull(file, prefix)
	if err != nil && read == 0 {
		return false
	}
	prefix = prefix[:read]
	for _, shim := range javascriptShims {
		if bytes.HasPrefix(prefix, shim) {
			return true
		}
	}
	return false
}

// makeExecutable gives a managed copy the execute bit it needs, on platforms
// that have one.
func (r *resolver) makeExecutable(candidate string) {
	if r.osName == "windows" {
		return
	}
	info, err := os.Stat(candidate)
	if err != nil {
		return
	}
	if info.Mode().Perm()&0o111 != 0o111 {
		_ = os.Chmod(candidate, info.Mode().Perm()|0o755)
	}
}

// install downloads, verifies, extracts, and installs the pinned archive for
// this platform, and returns the installed executable.
func (r *resolver) install(ctx context.Context) (string, error) {
	osName, arch := r.osName, r.arch
	if err := r.target(); err != nil {
		return "", err
	}
	asset := r.pin.AssetFor(osName, arch)
	if asset == nil {
		failure := &BinaryError{Failure{Message: fmt.Sprintf(
			"the pinned release %s publishes no archive for %s/%s. "+
				"Set ClientOptions.BinaryPath or FLASHBROWSE_BIN to a flashbrowse executable.",
			r.pin.Tag, osName, arch,
		)}}
		failure.BinaryPath = executableName(osName)
		return "", failure
	}
	if err := r.checkGlibc(asset); err != nil {
		return "", err
	}
	archive, err := r.download(ctx, asset)
	if err != nil {
		return "", err
	}
	executable, err := r.extract(asset, archive)
	if err != nil {
		return "", err
	}
	digest := hex.EncodeToString(sha256Sum(executable))
	if digest != asset.BinarySHA256 {
		failure := newVerificationError(fmt.Sprintf(
			"the executable inside %s hashes to %s, the pin says %s", asset.Name, digest, asset.BinarySHA256,
		))
		failure.BinaryPath = asset.Executable
		return "", failure
	}
	return r.installBytes(asset, executable)
}

// checkGlibc refuses a Linux archive this host's glibc is too old for, naming
// both versions.
func (r *resolver) checkGlibc(asset *Asset) error {
	if asset.MinGlibc == "" {
		return nil
	}
	detected, state := r.glibc()
	if state == glibcAbsent {
		failure := newBinaryError(fmt.Sprintf(
			"the %s archive links against glibc %s, and this host does not use glibc. "+
				"Set ClientOptions.BinaryPath or FLASHBROWSE_BIN to a compatible executable.",
			asset.Name, asset.MinGlibc,
		))
		failure.BinaryPath = asset.Executable
		return failure
	}
	if state == glibcUnknown {
		// Nothing could read this host's C library: an unread version is not
		// a version that is too old, so the archive is not refused on a
		// comparison nobody could make.
		return nil
	}
	required, requiredOK := parseGlibcVersion(asset.MinGlibc)
	actual, actualOK := parseGlibcVersion(detected)
	if requiredOK && actualOK && actual < required {
		failure := newBinaryError(fmt.Sprintf(
			"the bundled flashbrowse binary requires glibc %s or newer; this host has %s (detected). "+
				"Set ClientOptions.BinaryPath or FLASHBROWSE_BIN to a compatible executable.",
			asset.MinGlibc, detected,
		))
		failure.BinaryPath = asset.Executable
		failure.Stderr = fmt.Sprintf("The bundled Linux binary requires glibc %s or newer.", asset.MinGlibc)
		return failure
	}
	return nil
}

// parseGlibcVersion reads "2.39" as (2, 39).
func parseGlibcVersion(value string) (int, bool) {
	major, rest, found := strings.Cut(value, ".")
	if !found {
		return 0, false
	}
	minor, _, _ := strings.Cut(rest, ".")
	majorNumber, err := strconv.Atoi(major)
	if err != nil {
		return 0, false
	}
	minorNumber, err := strconv.Atoi(minor)
	if err != nil {
		return 0, false
	}
	return majorNumber*1000 + minorNumber, true
}

// download fetches an archive, checking its length and digest while it
// streams, and returns it only when both match the pin.
func (r *resolver) download(ctx context.Context, asset *Asset) ([]byte, error) {
	base := r.options.DownloadBaseURL
	if base == "" {
		base = r.env[downloadBaseEnv]
	}
	url := r.pin.ArchiveURL(asset, base)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, newBinaryError(fmt.Sprintf("could not download %s: %v", asset.Name, err))
	}
	request.Header.Set("user-agent", userAgent)
	request.Header.Set("accept", "application/octet-stream")
	client := r.transport
	if client == nil {
		timeout := r.options.DownloadTimeout
		if timeout <= 0 {
			timeout = DefaultDownloadTimeout
		}
		client = &http.Client{Timeout: timeout}
		// An archive is one request; the connection must not outlive it.
		defer client.CloseIdleConnections()
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, newBinaryError(fmt.Sprintf("could not download %s from %s: %v", asset.Name, url, err))
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, newBinaryError(fmt.Sprintf(
			"could not download %s: HTTP %d from %s", asset.Name, response.StatusCode, url,
		))
	}
	if response.ContentLength > asset.Size {
		failure := newVerificationError(fmt.Sprintf(
			"%s is %d bytes, the pin says %d", asset.Name, response.ContentLength, asset.Size,
		))
		failure.BinaryPath = asset.Executable
		return nil, failure
	}
	digest := sha256.New()
	archive := &bytes.Buffer{}
	var received int64
	buffer := make([]byte, downloadChunk)
	for {
		read, readErr := response.Body.Read(buffer)
		if read > 0 {
			received += int64(read)
			if received > asset.Size {
				failure := newVerificationError(fmt.Sprintf(
					"%s sent more than the pinned %d bytes", asset.Name, asset.Size,
				))
				failure.BinaryPath = asset.Executable
				return nil, failure
			}
			digest.Write(buffer[:read])
			archive.Write(buffer[:read])
		}
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) {
				return nil, newBinaryError(fmt.Sprintf("could not download %s: %v", asset.Name, readErr))
			}
			break
		}
	}
	if received != asset.Size {
		failure := newVerificationError(fmt.Sprintf(
			"%s arrived with %d bytes, the pin says %d", asset.Name, received, asset.Size,
		))
		failure.BinaryPath = asset.Executable
		return nil, failure
	}
	actual := hex.EncodeToString(digest.Sum(nil))
	if actual != asset.SHA256 {
		failure := newVerificationError(fmt.Sprintf(
			"%s hashes to %s, the pin says %s", asset.Name, actual, asset.SHA256,
		))
		failure.BinaryPath = asset.Executable
		return nil, failure
	}
	return archive.Bytes(), nil
}

// extract returns the executable inside an archive.
func (r *resolver) extract(asset *Asset, archive []byte) ([]byte, error) {
	reader := bytes.NewReader(archive)
	if asset.Format == "zip" {
		bundle, err := zip.NewReader(reader, int64(len(archive)))
		if err != nil {
			return nil, newVerificationError(fmt.Sprintf("%s is not a readable zip archive: %v", asset.Name, err))
		}
		for _, member := range bundle.File {
			if path.Base(member.Name) != asset.Executable {
				continue
			}
			file, err := member.Open()
			if err != nil {
				return nil, newVerificationError(fmt.Sprintf("%s carries no readable %s: %v", asset.Name, asset.Executable, err))
			}
			defer file.Close()
			return io.ReadAll(file)
		}
	} else {
		bundle, err := gzip.NewReader(reader)
		if err != nil {
			return nil, newVerificationError(fmt.Sprintf("%s is not a readable tar.gz archive: %v", asset.Name, err))
		}
		defer bundle.Close()
		members := tar.NewReader(bundle)
		for {
			header, err := members.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, newVerificationError(fmt.Sprintf("%s is not a readable tar.gz archive: %v", asset.Name, err))
			}
			if header.Typeflag != tar.TypeReg || path.Base(header.Name) != asset.Executable {
				continue
			}
			return io.ReadAll(members)
		}
	}
	failure := newVerificationError(fmt.Sprintf("%s carries no file named %s", asset.Name, asset.Executable))
	failure.BinaryPath = asset.Executable
	return nil, failure
}

// installBytes writes a verified executable into the cache, atomically, and
// returns its path.
func (r *resolver) installBytes(asset *Asset, contents []byte) (string, error) {
	directory := r.installRoot(asset)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return "", &DependencyError{Failure{Message: fmt.Sprintf(
			"could not create the flashbrowse cache directory %s: %v", directory, err,
		)}}
	}
	destination := filepath.Join(directory, asset.Executable)
	temporary, err := os.CreateTemp(directory, ".flashbrowse-*")
	if err != nil {
		return "", &DependencyError{Failure{Message: fmt.Sprintf(
			"could not write the flashbrowse cache directory %s: %v", directory, err,
		)}}
	}
	name := temporary.Name()
	cleanup := func() {
		temporary.Close()
		_ = os.Remove(name)
	}
	if _, err := temporary.Write(contents); err != nil {
		cleanup()
		return "", &DependencyError{Failure{Message: fmt.Sprintf(
			"could not write the flashbrowse executable %s: %v", name, err,
		)}}
	}
	if err := temporary.Sync(); err != nil {
		cleanup()
		return "", &DependencyError{Failure{Message: fmt.Sprintf(
			"could not flush the flashbrowse executable %s: %v", name, err,
		)}}
	}
	if err := temporary.Close(); err != nil {
		_ = os.Remove(name)
		return "", &DependencyError{Failure{Message: fmt.Sprintf(
			"could not close the flashbrowse executable %s: %v", name, err,
		)}}
	}
	if err := os.Chmod(name, 0o755); err != nil && runtime.GOOS != "windows" {
		_ = os.Remove(name)
		return "", &DependencyError{Failure{Message: fmt.Sprintf(
			"could not make the flashbrowse executable %s runnable: %v", name, err,
		)}}
	}
	if err := os.Rename(name, destination); err != nil {
		_ = os.Remove(name)
		return "", &DependencyError{Failure{Message: fmt.Sprintf(
			"could not install the flashbrowse executable %s: %v", destination, err,
		)}}
	}
	return destination, nil
}

// fileSHA256 is the digest of a file, read in chunks so a large binary does not
// have to fit in memory.
func fileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.CopyBuffer(digest, file, make([]byte, downloadChunk)); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

// sha256Sum is the digest of a byte slice.
func sha256Sum(data []byte) []byte {
	sum := sha256.Sum256(data)
	return sum[:]
}
