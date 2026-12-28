// Package update checks GitHub Releases for newer FlitzDrop versions without
// downloading or replacing the running executable.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	// Repository is the GitHub repository checked for releases.
	Repository = "grosstenv/FlitzDrop"
	// ReleasesPage is the fallback browser destination for available updates.
	ReleasesPage = "https://github.com/grosstenv/FlitzDrop/releases"
	// LatestReleaseAPI is the GitHub Releases API endpoint.
	LatestReleaseAPI = "https://api.github.com/repos/" + Repository + "/releases/latest"
)

// CurrentVersion is the running FlitzDrop version. It may be overridden at
// build time with -ldflags "-X flitzdrop/internal/update.CurrentVersion=...".
var CurrentVersion = "v1.1.14"

// Release describes the latest GitHub release.
type Release struct {
	TagName     string `json:"tag_name"`
	Name        string `json:"name"`
	Notes       string `json:"notes"`
	URL         string `json:"url"`
	PublishedAt string `json:"published_at"`
}

// Result is the outcome of comparing the current version with the latest
// published GitHub release.
type Result struct {
	CurrentVersion  string
	LatestVersion   string
	UpdateAvailable bool
	Release         Release
}

type githubRelease struct {
	TagName     string `json:"tag_name"`
	Name        string `json:"name"`
	Body        string `json:"body"`
	HTMLURL     string `json:"html_url"`
	PublishedAt string `json:"published_at"`
	Draft       bool   `json:"draft"`
	Prerelease  bool   `json:"prerelease"`
}

// Check queries GitHub Releases for the latest version and compares it with
// currentVersion using semantic version rules.
func Check(ctx context.Context, currentVersion string) (Result, error) {
	if strings.TrimSpace(currentVersion) == "" {
		currentVersion = CurrentVersion
	}
	current, err := parseVersion(currentVersion)
	if err != nil {
		return Result{}, fmt.Errorf("current version %q is invalid: %w", currentVersion, err)
	}

	requestCtx := ctx
	if requestCtx == nil {
		requestCtx = context.Background()
	}
	client := &http.Client{Timeout: 15 * time.Second}
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, LatestReleaseAPI, nil)
	if err != nil {
		return Result{}, fmt.Errorf("create update request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "FlitzDrop/"+strings.TrimPrefix(strings.TrimSpace(currentVersion), "v"))

	resp, err := client.Do(req)
	if err != nil {
		return Result{}, fmt.Errorf("check GitHub releases: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return Result{}, fmt.Errorf("read GitHub release response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		message := strings.TrimSpace(string(body))
		var payload struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(body, &payload) == nil && payload.Message != "" {
			message = payload.Message
		}
		if len(message) > 200 {
			message = message[:200] + "..."
		}
		if message == "" {
			message = resp.Status
		}
		return Result{}, fmt.Errorf("GitHub releases API returned %s: %s", resp.Status, message)
	}

	var latest githubRelease
	if err := json.Unmarshal(body, &latest); err != nil {
		return Result{}, fmt.Errorf("decode GitHub release: %w", err)
	}
	if strings.TrimSpace(latest.TagName) == "" {
		return Result{}, errors.New("latest GitHub release has no version tag")
	}
	parsedLatest, err := parseVersion(latest.TagName)
	if err != nil {
		return Result{}, fmt.Errorf("latest release tag %q is invalid: %w", latest.TagName, err)
	}

	releaseURL := strings.TrimSpace(latest.HTMLURL)
	if releaseURL == "" {
		releaseURL = ReleasesPage
	}
	name := strings.TrimSpace(latest.Name)
	if name == "" {
		name = strings.TrimSpace(latest.TagName)
	}
	notes := strings.TrimSpace(latest.Body)
	if notes == "" {
		notes = "No release notes were provided for this release."
	}

	result := Result{
		CurrentVersion:  normalizeDisplayVersion(currentVersion),
		LatestVersion:   normalizeDisplayVersion(latest.TagName),
		UpdateAvailable: compareVersions(parsedLatest, current) > 0,
		Release: Release{
			TagName:     strings.TrimSpace(latest.TagName),
			Name:        name,
			Notes:       notes,
			URL:         releaseURL,
			PublishedAt: latest.PublishedAt,
		},
	}
	return result, nil
}

// IsNewer reports whether latest is semantically newer than current.
func IsNewer(latest, current string) (bool, error) {
	latestVersion, err := parseVersion(latest)
	if err != nil {
		return false, err
	}
	currentVersion, err := parseVersion(current)
	if err != nil {
		return false, err
	}
	return compareVersions(latestVersion, currentVersion) > 0, nil
}

type semver struct {
	major      int
	minor      int
	patch      int
	prerelease string
}

func parseVersion(raw string) (semver, error) {
	value := strings.TrimSpace(raw)
	value = strings.TrimPrefix(value, "v")
	value = strings.TrimPrefix(value, "V")
	if value == "" {
		return semver{}, errors.New("empty version")
	}
	if index := strings.IndexByte(value, '+'); index >= 0 {
		value = value[:index]
	}
	prerelease := ""
	if index := strings.IndexByte(value, '-'); index >= 0 {
		prerelease = value[index+1:]
		value = value[:index]
	}
	parts := strings.Split(value, ".")
	if len(parts) == 0 || len(parts) > 3 {
		return semver{}, fmt.Errorf("expected major.minor.patch, got %q", raw)
	}
	numbers := [3]int{}
	for index, part := range parts {
		if part == "" {
			return semver{}, fmt.Errorf("missing numeric component in %q", raw)
		}
		number, err := strconv.Atoi(part)
		if err != nil || number < 0 {
			return semver{}, fmt.Errorf("invalid numeric component %q in %q", part, raw)
		}
		numbers[index] = number
	}
	return semver{major: numbers[0], minor: numbers[1], patch: numbers[2], prerelease: prerelease}, nil
}

func compareVersions(left, right semver) int {
	for _, pair := range [][2]int{{left.major, right.major}, {left.minor, right.minor}, {left.patch, right.patch}} {
		if pair[0] < pair[1] {
			return -1
		}
		if pair[0] > pair[1] {
			return 1
		}
	}
	if left.prerelease == right.prerelease {
		return 0
	}
	if left.prerelease == "" {
		return 1
	}
	if right.prerelease == "" {
		return -1
	}
	if left.prerelease < right.prerelease {
		return -1
	}
	return 1
}

func normalizeDisplayVersion(raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" {
		return value
	}
	if value[0] == 'v' || value[0] == 'V' {
		return "v" + strings.TrimSpace(value[1:])
	}
	return "v" + value
}
