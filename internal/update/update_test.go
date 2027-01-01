package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		version, current string
		want             bool
	}{
		{"0.4.0", "0.3.1", true},
		{"0.10.0", "0.9.9", true},
		{"v1.0.0", "0.9.9-dev", true},
		{"0.3.1", "0.3.1", false},
		{"0.3.1", "0.3.1-dev", false}, // built from source after the release
		{"0.3.0", "0.3.1", false},
		{"0.4", "0.3.1", false},
		{"0.4.0", "dev", false},
	} {
		if got := Newer(c.version, c.current); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.version, c.current, got)
		}
	}
}

func feed(t *testing.T, body string) string {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
	t.Cleanup(s.Close)
	return s.URL
}

func TestLatest(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	body := `{"tag_name":"v0.4.0","body":"new","html_url":"https://github.com/p","assets":[
	 {"name":"Bastion-Terminal-Setup-0.4.0.exe","size":5,"digest":"sha256:` + sum + `","browser_download_url":"https://x/e"},
	 {"name":"Bastion-Terminal-0.4.0-macOS.zip","size":7,"digest":null,"browser_download_url":"https://x/m"}]}`
	ctx := context.Background()
	r, err := latest(ctx, http.DefaultClient, feed(t, body), "windows")
	if err != nil {
		t.Fatal(err)
	}
	if r.Version != "0.4.0" || r.Notes != "new" || r.File == nil || r.File.SHA256 != sum || r.File.Size != 5 {
		t.Fatalf("%+v %+v", r, r.File)
	}
	// No checksum: not offered.
	if r, err = latest(ctx, http.DefaultClient, feed(t, body), "darwin"); err != nil || r.File != nil {
		t.Fatalf("%+v %v", r, err)
	}
	for _, bad := range []string{`{"tag_name":"nightly"}`, `{"tag_name":"v0.4.0-beta"}`, `oops`} {
		if _, err := latest(ctx, http.DefaultClient, feed(t, bad), "windows"); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestDownload(t *testing.T) {
	const data = "new version"
	h := sha256.Sum256([]byte(data))
	good := File{Name: "f.exe", URL: feed(t, data), Size: int64(len(data)), SHA256: hex.EncodeToString(h[:])}
	dir := filepath.Join(t.TempDir(), "updates")
	ctx := context.Background()

	var last int64
	p, err := Download(ctx, http.DefaultClient, &good, dir, func(n int64) { last = n })
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != data || last != good.Size {
		t.Fatalf("%q, progress %d", b, last)
	}

	for name, spoil := range map[string]func(*File){
		"checksum": func(f *File) { f.SHA256 = strings.Repeat("0", 64) },
		"longer":   func(f *File) { f.Size-- },
		"shorter":  func(f *File) { f.Size++ },
	} {
		f := good
		spoil(&f)
		if _, err := Download(ctx, http.DefaultClient, &f, dir, func(int64) {}); err != errDamaged {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("%s: the file was left behind", name)
		}
	}
}

func TestDownloadStalls(t *testing.T) {
	defer func(d time.Duration) { stall = d }(stall)
	stall = 100 * time.Millisecond
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "a")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer s.Close()
	f := File{Name: "f", URL: s.URL, Size: 2, SHA256: "x"}
	if _, err := Download(context.Background(), http.DefaultClient, &f, filepath.Join(t.TempDir(), "u"), func(int64) {}); err == nil || !strings.Contains(err.Error(), "замерло") {
		t.Fatal(err)
	}
}
