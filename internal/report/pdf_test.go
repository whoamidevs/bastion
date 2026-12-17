package report

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"

	"bastion/internal/inventory"
	"bastion/internal/security"
)

// pdfSample is sample() plus history, changes and long Cyrillic text.
func pdfSample() Report {
	r := sample()
	base := r.GeneratedAt
	r.History = []ScorePoint{
		{At: base.AddDate(0, -3, 0), Total: 31},
		{At: base.AddDate(0, -2, -10), Total: 48},
		{At: base.AddDate(0, -1, 0), Total: 66},
		{At: base.AddDate(0, 0, -7), Total: 74},
	}
	for i := 0; i < 34; i++ {
		r.Changes = append(r.Changes, ChangeLine{
			At:     base.Add(-time.Duration(i) * 26 * time.Hour),
			Title:  "Отключён вход по паролю",
			Detail: "Вход на сервер теперь возможен только по ключу; прежние настройки сохранены и могут быть возвращены одной кнопкой.",
		})
	}
	// A very long evidence line must wrap, not overflow.
	for i := range r.Findings {
		if r.Findings[i].Status == security.StatusFail {
			r.Findings[i].Evidence = strings.Repeat("очень длинное описание найденного ", 12) + "😀\tконец"
			break
		}
	}
	return r
}

func TestPDFRenders(t *testing.T) {
	r := pdfSample()
	b, err := PDF(r)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(b, []byte("%PDF-")) {
		t.Fatalf("not a PDF: %q", b[:min(len(b), 16)])
	}
	if len(b) < 20_000 {
		t.Errorf("suspiciously small PDF: %d bytes", len(b))
	}
	if !bytes.Contains(b, []byte("/FontFile2")) {
		t.Error("TrueType font is not embedded")
	}
	// Secrets and private paths never reach the PDF metadata or content.
	for _, bad := range []string{"id_ed25519", "SHA256:xyz"} {
		if bytes.Contains(b, []byte(bad)) {
			t.Errorf("pdf leaks %q", bad)
		}
	}
	// Note: byte-for-byte stability is not asserted — fpdf's font subsetter
	// iterates a map, so the embedded font stream varies between runs.
	// Footer page count: the second pass knows the total.
	d, err := renderPDF(r, 0)
	if err != nil {
		t.Fatal(err)
	}
	if d.PageNo() < 3 {
		t.Errorf("expected a multi-page report, got %d pages", d.PageNo())
	}

	// Minimal and empty-ish reports must still render.
	for _, m := range []Report{
		{Server: inventory.Server{Host: "10.0.0.1"}},
		{Server: inventory.Server{Host: "10.0.0.1"}, History: []ScorePoint{{At: time.Unix(0, 0), Total: 10}, {At: time.Unix(0, 0), Total: 120}}},
	} {
		if b, err := PDF(m); err != nil || !bytes.HasPrefix(b, []byte("%PDF-")) {
			t.Errorf("minimal pdf: %v", err)
		}
	}
}

// TestPDFFontsCoverCyrillic makes sure the embedded fonts have real glyphs
// for every character the report text uses.
func TestPDFFontsCoverCyrillic(t *testing.T) {
	text := "АБВГДЕЁЖЗИЙКЛМНОПРСТУФХЦЧШЩЪЫЬЭЮЯабвгдеёжзийклмнопрстуфхцчшщъыьэюя«»—–…·→№"
	for name, ttf := range map[string][]byte{"regular": goregular.TTF, "bold": gobold.TTF} {
		f, err := sfnt.Parse(ttf)
		if err != nil {
			t.Fatal(err)
		}
		var buf sfnt.Buffer
		for _, r := range text {
			if gi, err := f.GlyphIndex(&buf, r); err != nil || gi == 0 {
				t.Errorf("%s font lacks %q", name, r)
			}
		}
	}
}

func TestSavePDF(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "reports", "nested")
	p, err := SavePDF(dir, pdfSample())
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(p) != "web_prod_01-20261117-103015.pdf" {
		t.Errorf("name: %s", p)
	}
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if (unixModes && st.Mode().Perm() != 0o600) || st.Size() == 0 {
		t.Errorf("perm %o size %d", st.Mode().Perm(), st.Size())
	}
	if dst, _ := os.Stat(dir); unixModes && dst.Mode().Perm() != 0o700 {
		t.Errorf("dir perm %o", dst.Mode().Perm())
	}
	if _, err := SavePDF("", pdfSample()); err == nil {
		t.Error("empty dir must fail")
	}
	if out := os.Getenv("BASTION_SAMPLE_PDF"); out != "" {
		b, err := PDF(pdfSample())
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
