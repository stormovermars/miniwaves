package mw

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// mw fanfare fetch im (STR-034): downloads the npm package nodebb-plugin-soundpack-vintage-im 0.1.0 (MIT) from
// registry.npmjs.org, checks a pinned sha512 before reading the archive, and extracts only the six audio files
// that map to events into the "im" pair folder. The repository holds no audio. Same host allowlist and limited
// GET as mw update and mw leave fetch.

// vars so tests can point them at an httptest server and a generated tarball.
var (
	imTarballURL = "https://registry.npmjs.org/nodebb-plugin-soundpack-vintage-im/-/nodebb-plugin-soundpack-vintage-im-0.1.0.tgz"
	imSHA512     = "58d9d94e9c485ef46623c44e34d12f3ed36736dda9928505ed46aa25b3bcdc81ec95c012f40254c0186a364d8f6f7ef5bfa4f65555f58574a72643743cb22fdb"
	imMaxBytes   = int64(16 << 20)
	imMaxFile    = int64(8 << 20)
)

type imMapping struct{ Event, Entry, File string }

// imMap: one distinct file per event, from the real tarball (package/sounds/...). The ICQ "uh-oh" is icq.mp3.
var imMap = []imMapping{
	{"needs-you", "package/sounds/icq.mp3", "needs-you.mp3"},
	{"done", "package/sounds/msn-newalert.wav", "done.wav"},
	{"failed", "package/sounds/msn-nudge.wav", "failed.wav"},
	{"released", "package/sounds/msn-newemail.wav", "released.wav"},
	{"online", "package/sounds/msn-online.wav", "online.wav"},
	{"finale", "package/sounds/msn-vimdone.wav", "finale.wav"},
}

// imExtract reads the gzip tar and returns the wanted entries by tar path. Any unsafe entry name rejects the archive.
func imExtract(b []byte) (map[string][]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	want := map[string]bool{}
	for _, m := range imMap {
		want[m.Entry] = true
	}
	got := map[string][]byte{}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		n := strings.ReplaceAll(h.Name, "\\", "/")
		if strings.HasPrefix(n, "/") || filepath.IsAbs(h.Name) || strings.Contains(n, ":") || path.Clean(n) == ".." || strings.HasPrefix(path.Clean(n), "../") || strings.Contains("/"+n+"/", "/../") {
			return nil, fmt.Errorf("unsafe path in archive: %q (nothing written)", h.Name)
		}
		if h.Typeflag != tar.TypeReg || !want[n] {
			continue
		}
		if h.Size > imMaxFile {
			return nil, fmt.Errorf("%s: larger than %d bytes", n, imMaxFile)
		}
		data, err := io.ReadAll(io.LimitReader(tr, imMaxFile+1))
		if err != nil {
			return nil, err
		}
		got[n] = data
	}
	for _, m := range imMap {
		if len(got[m.Entry]) == 0 {
			return nil, fmt.Errorf("archive lacks %s", m.Entry)
		}
	}
	return got, nil
}

// imFetch downloads, verifies and installs the im sounds into dir/im. Nothing is written when any step fails.
func imFetch(dir string, force bool, out io.Writer) error {
	b, err := getAssetLimited(imTarballURL, imMaxBytes)
	if err != nil {
		return fmt.Errorf("fetch im: %w (nothing was written)", err)
	}
	sum := sha512.Sum512(b)
	if got := hex.EncodeToString(sum[:]); got != imSHA512 {
		return fmt.Errorf("fetch im: sha512 mismatch (got %.12s, want %.12s): rejected, nothing was written", got, imSHA512)
	}
	fmt.Fprintf(out, "ok   downloaded %d bytes, sha512 verified\n", len(b))
	files, err := imExtract(b)
	if err != nil {
		return fmt.Errorf("fetch im: %w", err)
	}
	folder := filepath.Join(dir, "im")
	if !force {
		var clash []string
		for _, m := range imMap {
			if f := findTrack(folder, m.Event); f != "" {
				clash = append(clash, f)
			}
		}
		if len(clash) > 0 {
			sort.Strings(clash)
			return fmt.Errorf("fetch im: %s already in %s; nothing was written (--force replaces them)", strings.Join(clash, ", "), folder)
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(dir, ".im-stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for _, m := range imMap {
		if err := os.WriteFile(filepath.Join(stage, m.File), files[m.Entry], 0o644); err != nil {
			return err
		}
	}
	lic := "Pair: im (Instant messenger sounds)\nSource: npm nodebb-plugin-soundpack-vintage-im 0.1.0 by Julian Lam (https://github.com/julianlam/nodebb-plugin-soundpack-vintage-im)\nLicense: MIT (per the package's package.json; the sounds are classic messenger clips)\nDownload: " + imTarballURL + "\nSHA-512: " + imSHA512 + "\n\n"
	for _, m := range imMap {
		lic += m.File + " = " + strings.TrimPrefix(m.Entry, "package/") + "\n"
	}
	if err := os.WriteFile(filepath.Join(stage, "LICENSE.txt"), []byte(lic), 0o644); err != nil {
		return err
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	if force { // replace whatever the user has for these events, whatever the extension
		for _, m := range imMap {
			for f := findTrack(folder, m.Event); f != ""; f = findTrack(folder, m.Event) {
				if err := os.Remove(f); err != nil {
					return err
				}
			}
		}
	}
	for _, m := range imMap {
		if err := os.Rename(filepath.Join(stage, m.File), filepath.Join(folder, m.File)); err != nil {
			return err
		}
		fmt.Fprintf(out, "ok   %s <- %s\n", m.File, strings.TrimPrefix(m.Entry, "package/"))
	}
	if err := os.Rename(filepath.Join(stage, "LICENSE.txt"), filepath.Join(folder, "LICENSE.txt")); err != nil {
		return err
	}
	rp := filepath.Join(folder, "README.txt")
	if _, err := os.Stat(rp); err != nil || force {
		if err := os.WriteFile(rp, []byte(imReadme()), 0o644); err != nil {
			return err
		}
	}
	fmt.Fprintln(out, "im ready: mw fanfare use im --event needs-you,done,failed,released,online (or mw fanfare use im for everything); mw fanfare test needs-you plays one")
	return nil
}
