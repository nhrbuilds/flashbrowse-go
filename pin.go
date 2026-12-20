package flashbrowse

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Asset is one platform archive a native release publishes, with the digests
// that make it safe to run.
type Asset struct {
	// Name is the archive's file name in the release.
	Name string `json:"name"`
	// OS is the pin's name for the operating system: "linux", "macos", or
	// "windows".
	OS string `json:"os"`
	// Arch is the pin's name for the machine: "x86_64" or "aarch64".
	Arch string `json:"arch"`
	// Format is the archive format, "tar.gz" or "zip".
	Format string `json:"format"`
	// Executable is the file name inside the archive.
	Executable string `json:"executable"`
	// Size is the archive's published length in bytes.
	Size int64 `json:"size"`
	// SHA256 is the archive's published digest.
	SHA256 string `json:"sha256"`
	// BinarySHA256 is the digest of the executable inside the archive, which
	// is what the client checks every time it runs a managed copy.
	BinarySHA256 string `json:"binary_sha256"`
	// MinGlibc is the oldest glibc a Linux executable links against, or empty
	// when the platform has no such floor.
	MinGlibc string `json:"min_glibc"`
}

// Pin is the native release this client drives. It is bundled with the
// package, byte for byte the same file every other flashbrowse client reads,
// and pins/native.json at the repository root is its source of truth.
type Pin struct {
	// Schema is the pin file's own version.
	Schema int `json:"schema"`
	// Repository is the GitHub repository that publishes the release.
	Repository string `json:"repository"`
	// Tag is the release tag, such as "v1.13.0".
	Tag string `json:"tag"`
	// Version is the release's version without the tag's "v".
	Version string `json:"version"`
	// Commit is the release commit, when the pin records one.
	Commit string `json:"commit"`
	// ReleaseURL is the release's page.
	ReleaseURL string `json:"release_url"`
	// Assets holds one archive per published platform.
	Assets []Asset `json:"assets"`
}

// AssetFor returns the archive the pin publishes for an os and an arch, or nil
// when it publishes none.
func (p *Pin) AssetFor(osName, arch string) *Asset {
	for index := range p.Assets {
		if p.Assets[index].OS == osName && p.Assets[index].Arch == arch {
			return &p.Assets[index]
		}
	}
	return nil
}

// ArchiveURL is where an archive is downloaded from: baseURL when one is given,
// otherwise the repository's release download for the pinned tag.
func (p *Pin) ArchiveURL(asset *Asset, baseURL string) string {
	if baseURL != "" {
		return strings.TrimRight(baseURL, "/") + "/" + asset.Name
	}
	return fmt.Sprintf("https://github.com/%s/releases/download/%s/%s", p.Repository, p.Tag, asset.Name)
}

// LoadPin returns the native release this package is pinned to.
func LoadPin() (*Pin, error) { return loadPin(nativePin) }

func loadPin(data []byte) (*Pin, error) {
	var pin Pin
	if err := json.Unmarshal(data, &pin); err != nil {
		return nil, fmt.Errorf("the bundled native pin is not valid JSON: %w", err)
	}
	if len(pin.Assets) == 0 {
		return nil, fmt.Errorf("the bundled native pin lists no assets")
	}
	if pin.Tag == "" || pin.Version == "" {
		return nil, fmt.Errorf("the bundled native pin has no tag or version")
	}
	return &pin, nil
}
