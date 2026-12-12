package mw

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha512"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func imTar(t *testing.T, extra map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	add := func(n, body string) {
		if err := tw.WriteHeader(&tar.Header{Name: n, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(body))
	}
	for _, m := range imMap {
		add(m.Entry, "audio-"+m.Event)
	}
	add("package/sounds/msn-type.wav", "unwanted")
	add("package/package.json", "{}")
	for n, b := range extra {
		add(n, b)
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func imServer(t *testing.T, tgz []byte, pin string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(tgz) }))
	t.Cleanup(srv.Close)
	ou, os512 := imTarballURL, imSHA512
	t.Cleanup(func() { imTarballURL, imSHA512 = ou, os512 })
	imTarballURL = srv.URL + "/pkg.tgz"
	if pin == "" {
		s := sha512.Sum512(tgz)
		pin = hex.EncodeToString(s[:])
	}
	imSHA512 = pin
}

func TestImFetchOK(t *testing.T) {
	imServer(t, imTar(t, nil), "")
	dir := t.TempDir()
	var out bytes.Buffer
	if err := imFetch(dir, false, &out); err != nil {
		t.Fatal(err, out.String())
	}
	seen := map[string]bool{}
	for _, m := range imMap {
		b, err := os.ReadFile(filepath.Join(dir, "im", m.File))
		if err != nil || string(b) != "audio-"+m.Event {
			t.Fatalf("%s: %q %v", m.File, b, err)
		}
		seen[m.File] = true
	}
	if len(seen) != 6 {
		t.Fatal("files not distinct")
	}
	es, _ := os.ReadDir(filepath.Join(dir, "im"))
	if len(es) != 8 { // six sounds + LICENSE.txt + README.txt, nothing else (no msn-type, no stage dir)
		t.Fatalf("%d entries", len(es))
	}
	if es, _ := os.ReadDir(dir); len(es) != 1 {
		t.Fatalf("stray entries next to im: %v", es)
	}
}

func TestImFetchShaMismatch(t *testing.T) {
	imServer(t, imTar(t, nil), strings.Repeat("0", 128))
	dir := t.TempDir()
	err := imFetch(dir, false, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "sha512 mismatch") {
		t.Fatal(err)
	}
	if es, _ := os.ReadDir(dir); len(es) != 0 {
		t.Fatalf("wrote %v", es)
	}
}

func TestImFetchPathTraversal(t *testing.T) {
	for _, n := range []string{"../evil.wav", "package/../../evil.wav", "/abs/evil.wav"} {
		imServer(t, imTar(t, map[string]string{n: "x"}), "")
		dir := t.TempDir()
		err := imFetch(dir, false, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "unsafe path") {
			t.Fatalf("%s: %v", n, err)
		}
		if es, _ := os.ReadDir(dir); len(es) != 0 {
			t.Fatalf("%s: wrote %v", n, es)
		}
	}
}

func TestImFetchNoOverwriteWithoutForce(t *testing.T) {
	imServer(t, imTar(t, nil), "")
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "im"), 0o755)
	mine := filepath.Join(dir, "im", "needs-you.wav") // other extension still counts as the user's file
	os.WriteFile(mine, []byte("mine"), 0o644)
	err := imFetch(dir, false, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(mine); string(b) != "mine" {
		t.Fatal("overwritten")
	}
	if es, _ := os.ReadDir(filepath.Join(dir, "im")); len(es) != 1 {
		t.Fatalf("partial write: %v", es)
	}
	if err := imFetch(dir, true, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mine); err == nil {
		t.Fatal("old file kept next to the new one")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "im", "needs-you.mp3")); string(b) != "audio-needs-you" {
		t.Fatal("not replaced")
	}
}

func TestImPinMatchesRealPackageShape(t *testing.T) {
	if len(imSHA512) != 128 {
		t.Fatal("pin must be a hex sha512")
	}
	seen := map[string]bool{}
	for _, m := range imMap {
		if seen[m.Entry] || seen[m.File] {
			t.Fatal("not distinct")
		}
		seen[m.Entry], seen[m.File] = true, true
	}
}

func TestFanfareEventsGolden(t *testing.T) {
	got := fanfareEventsTable
	p := filepath.Join("testdata", "golden-fanfare-events.txt")
	if os.Getenv("UPDATE_GOLDEN") != "" {
		os.WriteFile(p, []byte(got), 0o644)
	}
	want, err := os.ReadFile(p)
	if err != nil || string(want) != got {
		t.Fatalf("events table differs from %s", p)
	}
	for _, e := range fanfareEventNames {
		if !strings.Contains(got, e+" ") {
			t.Fatalf("missing %s", e)
		}
	}
}

func TestImURLCheckExactAndNoRedirect(t *testing.T) {
	if imPinnedURL != imTarballURL || !strings.HasPrefix(imPinnedURL, "https://registry.npmjs.org/") {
		t.Fatal("pinned URL")
	}
	for _, u := range []string{imPinnedURL + "x", "http://registry.npmjs.org/nodebb-plugin-soundpack-vintage-im/-/nodebb-plugin-soundpack-vintage-im-0.1.0.tgz", "https://registry.npmjs.org/other/-/other-1.0.0.tgz", "https://github.com/a"} {
		pu, _ := url.Parse(u)
		if imURLCheck(pu) == nil {
			t.Errorf("accepted %s", u)
		}
	}
	// a redirect from the allowed URL is refused
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/other" {
			t.Error("followed the redirect")
		}
		http.Redirect(w, r, "/other", http.StatusFound)
	}))
	defer srv.Close()
	ou := imTarballURL
	t.Cleanup(func() { imTarballURL = ou })
	imTarballURL = srv.URL + "/pkg.tgz"
	if err := imFetch(t.TempDir(), false, &bytes.Buffer{}); err == nil {
		t.Fatal("redirect accepted")
	}
}

func TestImFetchShadowingAndLicense(t *testing.T) {
	imServer(t, imTar(t, nil), "")
	dir := t.TempDir()
	f := filepath.Join(dir, "im")
	os.MkdirAll(f, 0o755)
	os.WriteFile(filepath.Join(f, "fanfare.mp3"), []byte("mine"), 0o644) // would win over done.wav
	if err := imFetch(dir, false, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "fanfare.mp3") {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(f, "fanfare.mp3"))
	os.WriteFile(filepath.Join(f, "LICENSE.txt"), []byte("mine"), 0o644)
	if err := imFetch(dir, false, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "LICENSE.txt") {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(f, "fanfare.mp3"), []byte("mine"), 0o644)
	if err := imFetch(dir, true, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f, "fanfare.mp3")); err == nil {
		t.Fatal("shadowing fanfare.mp3 kept")
	}
	if b, _ := os.ReadFile(filepath.Join(f, "LICENSE.txt")); string(b) == "mine" {
		t.Fatal("license not replaced")
	}
	if es, _ := os.ReadDir(dir); len(es) != 1 {
		t.Fatalf("stage left behind: %v", es)
	}
}
