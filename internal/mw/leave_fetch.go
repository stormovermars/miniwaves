package mw

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// mw leave fetch (STR-031): downloads the three goodbye videos from a GitHub release of this repo, checks
// each against a pinned sha256, then runs the normal import path (which extracts the audio). It uses
// update's asset client, so the host allowlist and redirect checks are the same as mw update's.

const (
	leaveFetchFallbackTag = "v0.3.29" // the release the videos were first attached to
	leaveFetchMaxBytes    = 32 << 20  // each video is about 4 MB; anything over this is refused
)

type leaveAsset struct{ Name, File, SHA256 string }

// leaveAssets are the pinned files, in leaveNames order.
var leaveAssets = []leaveAsset{
	{"man", "leave-man.mp4", "dbc2aa283da579d739555b0053a9c3ed2f1df189e6e15005ef2833ee145ca6af"},
	{"woman", "leave-woman.mp4", "b1ddc267d044ec72a1dc1f0f68b2e5413d7eb303ceb0f2a9f6bb5ebcd0855d65"},
	{"child", "leave-child.mp4", "b3a9d6dc4c4af006f8622e6ab32a640ec46cc584d70d1f40056cd3ee6b3454be"},
}

// leaveReleaseBase is the release download prefix (var so tests can point it at an httptest server).
var leaveReleaseBase = "https://github.com/stormovermars/" + repoName + "/releases/download/"

// leaveTags are the releases to try in order: the running version's, then the fallback.
func leaveTags() []string {
	tags := []string{"v" + strings.TrimPrefix(version, "v")}
	if tags[0] != leaveFetchFallbackTag {
		tags = append(tags, leaveFetchFallbackTag)
	}
	return tags
}

// getAssetLimited is getAsset with a hard size limit that errors instead of truncating.
func getAssetLimited(u string, max int64) ([]byte, error) {
	pu, err := url.Parse(u)
	if err != nil {
		return nil, err
	}
	if err := assetURLCheck(pu); err != nil {
		return nil, err
	}
	resp, err := assetClient.Get(u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("GET %s: %s", u, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, fmt.Errorf("GET %s: larger than %d bytes", u, max)
	}
	return b, nil
}

// leaveFetchOne downloads one asset, trying each tag, and returns bytes whose sha256 matches the pin.
func leaveFetchOne(a leaveAsset, tags []string) ([]byte, error) {
	var last error
	for _, tag := range tags {
		b, err := getAssetLimited(leaveReleaseBase+tag+"/"+a.File, leaveFetchMaxBytes)
		if err == nil {
			sum := sha256.Sum256(b)
			if hex.EncodeToString(sum[:]) == a.SHA256 {
				return b, nil
			}
			err = fmt.Errorf("checksum mismatch for %s in %s: rejected", a.File, tag)
		}
		last = err
	}
	return nil, last
}

// leaveFetch downloads and verifies all three videos into a temp dir, and only then imports them, so a
// failure leaves the leave folder untouched.
func leaveFetch(out io.Writer) error {
	tmp, err := os.MkdirTemp("", "mw-leave-fetch-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	as := map[string]string{}
	tags := leaveTags()
	for _, a := range leaveAssets {
		b, err := leaveFetchOne(a, tags)
		if err != nil {
			return fmt.Errorf("fetch %s: %w (nothing was imported)", a.Name, err)
		}
		if err := os.WriteFile(filepath.Join(tmp, a.File), b, 0o600); err != nil {
			return err
		}
		as[a.Name] = a.File
		fmt.Fprintf(out, "ok   downloaded %s (%d bytes, sha256 verified)\n", a.File, len(b))
	}
	if len(as) != len(leaveNames) {
		return errors.New("leave fetch: incomplete asset list")
	}
	return leaveImport(tmp, as, out)
}
