package desktop

import (
	"runtime"
	"strings"
)

// Remote (Linux) file names may hold characters a local disk refuses or
// treats specially. localName turns one remote path component into a name that
// is safe to create on this computer:
//   - "/" and NUL never survive, and "." / ".." become "_" so nothing escapes
//     the chosen folder;
//   - on Windows also \ : * ? " < > | and control characters, trailing dots and
//     spaces, and the reserved device names (CON, NUL, COM1…) are replaced —
//     a remote file called `..\..\x` or `CON` would otherwise land outside the
//     folder or fail.
func localName(name string) string {
	return localNameFor(runtime.GOOS, name)
}

func localNameFor(goos, name string) string {
	win := goos == "windows"
	var b strings.Builder
	for _, r := range name {
		switch {
		case r == '/' || r == 0:
			b.WriteRune('_')
		case win && (r < 32 || strings.ContainsRune(`\:*?"<>|`, r)):
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	s := b.String()
	if win {
		s = strings.TrimRight(s, ". ")
		stem := strings.ToUpper(s)
		if i := strings.IndexByte(stem, '.'); i >= 0 {
			stem = stem[:i]
		}
		stem = strings.TrimRight(stem, " ")
		if isReservedWinName(stem) {
			s = "_" + s
		}
	}
	if s == "" || s == "." || s == ".." {
		s = "_" + strings.ReplaceAll(s, ".", "_")
	}
	return s
}

func isReservedWinName(stem string) bool {
	switch stem {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	if len(stem) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) {
		c := stem[3]
		return c >= '1' && c <= '9' || strings.ContainsRune("¹²³", rune(c))
	}
	return false
}

// localRel maps a slash-separated remote relative path to local components,
// each made safe with localName.
func localRel(rel string) []string {
	parts := strings.Split(rel, "/")
	out := parts[:0]
	for _, p := range parts {
		if p == "" {
			continue
		}
		out = append(out, localName(p))
	}
	return out
}

// caseInsensitiveFS: the default file systems on Windows (NTFS) and macOS
// (APFS) treat "A" and "a" as the same file.
func caseInsensitiveFS() bool {
	return runtime.GOOS == "windows" || runtime.GOOS == "darwin"
}

// fsKey is how the local disk compares names.
func fsKey(p string) string {
	if caseInsensitiveFS() {
		return strings.ToLower(p)
	}
	return p
}
