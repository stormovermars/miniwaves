package mw

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// leaveFetchEnv serves files per path, pins leaveAssets to their hashes, and fakes the audio extractor.
func leaveFetchEnv(t *testing.T, files map[string][]byte) (base string, hits *[]string) {
	t.Helper()
	leaveEnv(t)
	var mu sync.Mutex
	var h []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		h = append(h, r.URL.Path)
		mu.Unlock()
		if b, ok := files[r.URL.Path]; ok {
			w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	oa, ob, oc, ox, ov := leaveAssets, leaveReleaseBase, assetURLCheck, leaveExtract, version
	t.Cleanup(func() { leaveAssets, leaveReleaseBase, assetURLCheck, leaveExtract, version = oa, ob, oc, ox, ov })
	su, _ := url.Parse(srv.URL)
	assetURLCheck = func(u *url.URL) error {
		if u.Host == su.Host {
			return nil
		}
		return oc(u)
	}
	leaveReleaseBase = srv.URL + "/dl/"
	leaveExtract = func(in, out string) error { return os.WriteFile(out, []byte("aud"), 0o644) }
	version = "0.3.99"
	ot := leaveReleaseTags
	leaveReleaseTags = func() []string { return nil } // no network: only the running and the fallback tag
	t.Cleanup(func() { leaveReleaseTags = ot })
	return srv.URL, &h
}

func pinFor(name string, b []byte) leaveAsset {
	s := sha256.Sum256(b)
	return leaveAsset{name, "leave-" + name + ".mp4", hex.EncodeToString(s[:])}
}

func TestLeaveFetchOK(t *testing.T) {
	files := map[string][]byte{}
	var pins []leaveAsset
	for _, n := range leaveNames {
		b := []byte("video-" + n)
		pins = append(pins, pinFor(n, b))
		files["/dl/v0.3.99/leave-"+n+".mp4"] = b
	}
	leaveFetchEnv(t, files)
	leaveAssets = pins
	var out bytes.Buffer
	if err := leaveFetch(&out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	for _, n := range leaveNames {
		v, a := leaveMedia(n)
		if v == "" || a == "" {
			t.Fatalf("%s video=%q audio=%q", n, v, a)
		}
	}
}

func TestLeaveFetchFallbackRelease(t *testing.T) {
	files := map[string][]byte{}
	var pins []leaveAsset
	for _, n := range leaveNames {
		b := []byte("video-" + n)
		pins = append(pins, pinFor(n, b))
		files["/dl/"+leaveFetchFallbackTag+"/leave-"+n+".mp4"] = b // not attached to the running version's release
	}
	_, hits := leaveFetchEnv(t, files)
	leaveAssets = pins
	if err := leaveFetch(&bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(*hits, " "), "/dl/v0.3.99/leave-man.mp4") {
		t.Fatalf("running version not tried first: %v", *hits)
	}
	if v, a := leaveMedia("child"); v == "" || a == "" {
		t.Fatal("fallback import missing")
	}
}

func TestLeaveFetchShaMismatchWritesNothing(t *testing.T) {
	files := map[string][]byte{}
	var pins []leaveAsset
	for _, n := range leaveNames {
		b := []byte("video-" + n)
		pins = append(pins, pinFor(n, b))
		files["/dl/v0.3.99/leave-"+n+".mp4"] = b
		files["/dl/"+leaveFetchFallbackTag+"/leave-"+n+".mp4"] = b
	}
	files["/dl/v0.3.99/leave-child.mp4"] = []byte("tampered")
	files["/dl/"+leaveFetchFallbackTag+"/leave-child.mp4"] = []byte("tampered")
	leaveFetchEnv(t, files)
	leaveAssets = pins
	err := leaveFetch(&bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("want checksum error, got %v", err)
	}
	if _, serr := os.Stat(leaveDir()); serr == nil {
		es, _ := os.ReadDir(leaveDir())
		if len(es) != 0 {
			t.Fatalf("files written despite mismatch: %v", es)
		}
	}
}

func TestLeaveFetchDisallowedHost(t *testing.T) {
	files := map[string][]byte{"/dl/v0.3.99/leave-man.mp4": []byte("x")}
	leaveFetchEnv(t, files)
	// restore the real allowlist: the httptest host (plain http, 127.0.0.1) must be refused
	assetURLCheck = func(u *url.URL) error {
		if u.Scheme == "https" && u.Host == "github.com" {
			return nil
		}
		return os.ErrPermission
	}
	err := leaveFetch(&bytes.Buffer{})
	if err == nil {
		t.Fatal("disallowed host accepted")
	}
	if es, _ := os.ReadDir(filepath.Join(leaveDir())); len(es) != 0 {
		t.Fatalf("written: %v", es)
	}
}

func TestLeaveFetchSizeLimit(t *testing.T) {
	big := bytes.Repeat([]byte("a"), leaveFetchMaxBytes+10)
	leaveFetchEnv(t, map[string][]byte{"/dl/v0.3.99/leave-man.mp4": big, "/dl/" + leaveFetchFallbackTag + "/leave-man.mp4": big})
	err := leaveFetch(&bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("got %v", err)
	}
}

func TestLeaveFetchPinsAreWellFormed(t *testing.T) {
	if len(leaveAssets) != 3 {
		t.Fatal("three assets")
	}
	for i, a := range leaveAssets {
		if a.Name != leaveNames[i] || len(a.SHA256) != 64 || a.File != "leave-"+a.Name+".mp4" {
			t.Fatalf("%+v", a)
		}
	}
}

func TestLeaveImportNoDirSuggestsFetch(t *testing.T) {
	leaveEnv(t)
	wantErr(t, "mw leave fetch", "leave", "import")
}

// A 302 from an allowed host to a host off the allowlist is refused, and nothing is imported.
func TestLeaveFetchRedirectOffAllowlist(t *testing.T) {
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("evil")) }))
	t.Cleanup(evil.Close)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evil.URL+"/x.mp4", http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	leaveFetchEnv(t, nil)
	su, _ := url.Parse(srv.URL)
	assetURLCheck = func(u *url.URL) error {
		if u.Host == su.Host {
			return nil
		}
		return os.ErrPermission
	}
	leaveReleaseBase = srv.URL + "/dl/"
	err := leaveFetch(&bytes.Buffer{})
	if err == nil {
		t.Fatal("redirect off the allowlist followed")
	}
	if es, _ := os.ReadDir(leaveDir()); len(es) != 0 {
		t.Fatalf("written: %v", es)
	}
}

// The newest release that carries the videos is found when neither the running version nor the fallback has them.
func TestLeaveFetchNewestReleaseWithAssets(t *testing.T) {
	files := map[string][]byte{}
	var pins []leaveAsset
	for _, n := range leaveNames {
		b := []byte("video-" + n)
		pins = append(pins, pinFor(n, b))
		files["/dl/v0.3.50/leave-"+n+".mp4"] = b
	}
	leaveFetchEnv(t, files)
	leaveAssets = pins
	leaveReleaseTags = func() []string { return []string{"v0.3.60", "v0.3.50", "v0.3.40"} }
	var out bytes.Buffer
	if err := leaveFetch(&out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "wrong mapping") {
		t.Fatalf("hint after a fetch: %s", out.String())
	}
	if v, a := leaveMedia("man"); v == "" || a == "" {
		t.Fatal("not imported")
	}
}

// A failed audio extraction keeps the previously imported video and audio.
func TestLeaveImportKeepsOldOnFailure(t *testing.T) {
	leaveEnv(t)
	putMedia(t, "man.mp4", "man.m4a")
	src := t.TempDir()
	os.WriteFile(filepath.Join(src, "man.mp4"), []byte("new"), 0o644)
	old := leaveExtract
	t.Cleanup(func() { leaveExtract = old })
	leaveExtract = func(in, out string) error { return os.ErrInvalid }
	if err := leaveImport(src, map[string]string{"man": "man.mp4"}, &bytes.Buffer{}); err == nil {
		t.Fatal("extractor failure not reported")
	}
	b, _ := os.ReadFile(filepath.Join(leaveDir(), "man.mp4"))
	if string(b) != "x" {
		t.Fatalf("old video replaced: %q", b)
	}
	if _, err := os.Stat(filepath.Join(leaveDir(), "man.m4a")); err != nil {
		t.Fatal("old audio lost")
	}
	es, _ := os.ReadDir(leaveDir())
	if len(es) != 2 {
		t.Fatalf("temp files left: %v", es)
	}
}
