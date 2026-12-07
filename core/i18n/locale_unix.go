//go:build !windows

package i18n

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// DetectSystemLocale inspects LANGUAGE, LC_ALL, LC_MESSAGES, LANG (and AppleLanguages on macOS).
func DetectSystemLocale() string {
	if langs := os.Getenv("LANGUAGE"); langs != "" {
		for _, part := range strings.Split(langs, ":") {
			if norm := Normalize(part); norm != "" {
				return norm
			}
		}
	}
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(key); v != "" {
			if norm := Normalize(v); norm != "" {
				return norm
			}
		}
	}
	if runtime.GOOS == "darwin" {
		if out, err := exec.Command("defaults", "read", "-g", "AppleLanguages").Output(); err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				clean := strings.Trim(strings.TrimSpace(line), `",()`)
				if norm := Normalize(clean); norm != "" {
					return norm
				}
			}
		}
	}
	return ""
}
