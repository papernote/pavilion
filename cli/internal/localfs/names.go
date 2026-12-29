// Package localfs writes untrusted names and verified content to disk without leaving the target folder.
package localfs

import (
	"fmt"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"pavilion/cli/internal/crypto"
)

// ReservedPrefix marks names that belong to pavilion inside local folders.
const ReservedPrefix = ".pavilion-"

// CheckName must pass before a decrypted name becomes a path component.
func CheckName(name string) error { return checkName(name, runtime.GOOS == "windows") }

func checkName(name string, windows bool) error {
	if err := crypto.CheckDiskName(name); err != nil {
		return err
	}
	if !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl) {
		return fmt.Errorf("%w: control characters", crypto.ErrUnsafeName)
	}
	if isDeviceName(name) {
		return fmt.Errorf("%w: reserved on Windows", crypto.ErrUnsafeName)
	}
	if windows && (strings.ContainsAny(name, `<>:"|?*`) || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ")) {
		return fmt.Errorf("%w: not allowed on Windows", crypto.ErrUnsafeName)
	}
	return nil
}

func isDeviceName(name string) bool {
	stem, _, _ := strings.Cut(name, ".")
	stem, _, _ = strings.Cut(stem, ":")
	stem = strings.ToUpper(strings.TrimRight(stem, " "))
	switch stem {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	if port, ok := strings.CutPrefix(stem, "COM"); ok {
		return isPortNumber(port)
	}
	port, ok := strings.CutPrefix(stem, "LPT")
	return ok && isPortNumber(port)
}

func isPortNumber(s string) bool {
	r, size := utf8.DecodeRuneInString(s)
	return size > 0 && size == len(s) && strings.ContainsRune("123456789¹²³", r)
}

// CaseInsensitive is the usual behaviour of the platform's filesystems.
func CaseInsensitive() bool { return runtime.GOOS == "windows" || runtime.GOOS == "darwin" }

// Fold maps names that such a filesystem considers equal to one string.
func Fold(name string) string {
	return norm.NFC.String(strings.ToLower(strings.ToUpper(norm.NFC.String(name))))
}
