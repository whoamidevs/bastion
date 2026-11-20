package desktop

import "testing"

func TestLocalNameFor(t *testing.T) {
	cases := []struct{ goos, in, want string }{
		{"darwin", "report:2024.txt", "report:2024.txt"},
		{"darwin", "..", "___"},
		{"windows", "report:2024.txt", "report_2024.txt"},
		{"windows", `..\..\evil.exe`, `.._.._evil.exe`},
		{"windows", "what?.log", "what_.log"},
		{"windows", "CON", "_CON"},
		{"windows", "nul.txt", "_nul.txt"},
		{"windows", "com1", "_com1"},
		{"windows", "COM10", "COM10"},
		{"windows", "console.log", "console.log"},
		{"windows", "name. ", "name"},
		{"windows", "...", "_"},
		{"windows", "файл.txt", "файл.txt"},
		{"linux", "a\x00b", "a_b"},
	}
	for _, c := range cases {
		if got := localNameFor(c.goos, c.in); got != c.want {
			t.Errorf("%s %q: got %q want %q", c.goos, c.in, got, c.want)
		}
	}
}
