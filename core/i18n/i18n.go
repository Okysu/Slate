package i18n

import (
	"embed"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/BurntSushi/toml"
)

const (
	LangZH = "zh-CN"
	LangEN = "en"
)

//go:embed locales/*.toml
var localeFS embed.FS

var (
	mu           sync.RWMutex
	currentLang  = LangZH
	catalogs     = map[string]map[string]string{}
	placeholderR = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)
)

func init() {
	mustLoad(LangZH, "locales/zh-CN.toml")
	mustLoad(LangEN, "locales/en.toml")
}

func mustLoad(lang, path string) {
	raw, err := localeFS.ReadFile(path)
	if err != nil {
		panic(fmt.Sprintf("i18n: failed to read embedded %s: %v", path, err))
	}
	var tree map[string]any
	if _, err := toml.Decode(string(raw), &tree); err != nil {
		panic(fmt.Sprintf("i18n: failed to parse %s: %v", path, err))
	}
	flat := make(map[string]string)
	flatten("", tree, flat)
	catalogs[lang] = flat
}

func flatten(prefix string, m map[string]any, out map[string]string) {
	for k, v := range m {
		full := k
		if prefix != "" {
			full = prefix + "." + k
		}
		switch tv := v.(type) {
		case map[string]any:
			flatten(full, tv, out)
		case string:
			out[full] = tv
		}
	}
}

// Normalize maps raw locale tags (e.g. zh_CN.UTF-8, zh-Hans, en_US) to "zh-CN" or "en".
// Unrecognized values (including C, POSIX, empty) return "" so resolution falls through without error.
func Normalize(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	// Strip encoding (.UTF-8) and modifier (@euro)
	if idx := strings.IndexAny(s, ".@"); idx >= 0 {
		s = s[:idx]
	}
	s = strings.ToLower(strings.ReplaceAll(s, "_", "-"))
	switch {
	case s == "zh" || s == "zh-cn" || strings.HasPrefix(s, "zh-hans"):
		return LangZH
	case s == "en" || strings.HasPrefix(s, "en-"):
		return LangEN
	default:
		return ""
	}
}

// PrescanLangFlag extracts `--lang <val>` or `--lang=<val>` from raw CLI args before cobra parses flags.
func PrescanLangFlag(args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if strings.HasPrefix(a, "--lang=") {
			return strings.TrimPrefix(a, "--lang=")
		}
		if a == "--lang" && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// Resolve selects the active language following the 5-level priority:
// 1. CLI --lang
// 2. Env GIT_SLATE_LANG
// 3. User config `language`
// 4. OS system locale
// 5. Default fallback: zh-CN
func Resolve(cliFlag, envVar, userConfigLang, osLocale string) string {
	for _, candidate := range []string{cliFlag, envVar, userConfigLang, osLocale} {
		if norm := Normalize(candidate); norm != "" {
			return norm
		}
	}
	return LangZH
}

// InitFromEnv resolves and sets the active language using current process environment and OS locale.
func InitFromEnv(cliFlag, userConfigLang string) string {
	lang := Resolve(cliFlag, os.Getenv("GIT_SLATE_LANG"), userConfigLang, DetectSystemLocale())
	SetLanguage(lang)
	return lang
}

// SetLanguage sets the active language (normalized; defaults to zh-CN if invalid).
func SetLanguage(lang string) string {
	norm := Normalize(lang)
	if norm == "" {
		norm = LangZH
	}
	mu.Lock()
	currentLang = norm
	mu.Unlock()
	return norm
}

// Language returns the currently active language ("zh-CN" or "en").
func Language() string {
	mu.RLock()
	defer mu.RUnlock()
	return currentLang
}

// T translates key using the active language with named parameter substitution.
// Lookup order: current language -> en -> key itself (reported to debug stderr if GIT_SLATE_DEBUG=1).
func T(key string, params ...map[string]any) string {
	return TLang(Language(), key, params...)
}

// TLang translates key for a specific language with fallback: lang -> en -> key.
func TLang(lang, key string, params ...map[string]any) string {
	mu.RLock()
	var tmpl string
	var ok bool
	if cat, exists := catalogs[lang]; exists {
		tmpl, ok = cat[key]
	}
	if !ok && lang != LangEN {
		if enCat, exists := catalogs[LangEN]; exists {
			tmpl, ok = enCat[key]
		}
	}
	mu.RUnlock()

	if !ok {
		if os.Getenv("GIT_SLATE_DEBUG") != "" {
			fmt.Fprintf(os.Stderr, "[i18n:missing] lang=%s key=%s\n", lang, key)
		}
		return key
	}

	if len(params) == 0 || params[0] == nil {
		return tmpl
	}
	p := params[0]
	return placeholderR.ReplaceAllStringFunc(tmpl, func(match string) string {
		name := match[1 : len(match)-1]
		if v, exists := p[name]; exists {
			return fmt.Sprint(v)
		}
		return match
	})
}

// Catalog returns a complete flat key->template map for lang (with fallback to en) for GUI consumption.
func Catalog(lang string) map[string]string {
	norm := Normalize(lang)
	if norm == "" {
		norm = LangZH
	}
	mu.RLock()
	defer mu.RUnlock()
	out := make(map[string]string)
	for k, v := range catalogs[LangEN] {
		out[k] = v
	}
	for k, v := range catalogs[norm] {
		out[k] = v
	}
	return out
}

// RawCatalog returns a copy of the exact embedded catalog for lang (used by consistency tests).
func RawCatalog(lang string) map[string]string {
	mu.RLock()
	defer mu.RUnlock()
	src := catalogs[lang]
	out := make(map[string]string, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

// Placeholders extracts sorted unique placeholder names from a template string.
func Placeholders(tmpl string) []string {
	matches := placeholderR.FindAllStringSubmatch(tmpl, -1)
	seen := make(map[string]bool)
	var out []string
	for _, m := range matches {
		if len(m) >= 2 && !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	sort.Strings(out)
	return out
}
