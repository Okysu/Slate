package i18n

import (
	"reflect"
	"testing"
)

// TestLocaleKeyAndPlaceholderConsistency enforces that zh-CN.toml and en.toml have the exact same
// key set and identical named placeholder sets for every key (CI gate).
func TestLocaleKeyAndPlaceholderConsistency(t *testing.T) {
	zh := RawCatalog(LangZH)
	en := RawCatalog(LangEN)

	for k, zhVal := range zh {
		enVal, ok := en[k]
		if !ok {
			t.Errorf("key %q exists in zh-CN.toml but is missing in en.toml", k)
			continue
		}
		zhP := Placeholders(zhVal)
		enP := Placeholders(enVal)
		if !reflect.DeepEqual(zhP, enP) {
			t.Errorf("placeholder mismatch for key %q: zh-CN=%v vs en=%v", k, zhP, enP)
		}
	}
	for k := range en {
		if _, ok := zh[k]; !ok {
			t.Errorf("key %q exists in en.toml but is missing in zh-CN.toml", k)
		}
	}
}

// TestMissingKeyFallback verifies: zh-CN missing -> en; en missing -> key itself without panic.
func TestMissingKeyFallback(t *testing.T) {
	mu.Lock()
	origZH := catalogs[LangZH]["cmd.version.short"]
	delete(catalogs[LangZH], "cmd.version.short")
	mu.Unlock()
	defer func() {
		mu.Lock()
		catalogs[LangZH]["cmd.version.short"] = origZH
		mu.Unlock()
	}()

	// Missing in zh-CN -> falls back to en
	if got := TLang(LangZH, "cmd.version.short"); got != catalogs[LangEN]["cmd.version.short"] {
		t.Fatalf("expected fallback to en (%q), got %q", catalogs[LangEN]["cmd.version.short"], got)
	}
	// Missing in both -> returns key itself
	if got := TLang(LangEN, "nonexistent.missing.key"); got != "nonexistent.missing.key" {
		t.Fatalf("expected missing key to return key itself, got %q", got)
	}
}

// TestResolvePriority covers all 5 language selection levels and normalization edge cases.
func TestResolvePriority(t *testing.T) {
	cases := []struct {
		name           string
		cli, env, cfg  string
		osLoc          string
		want           string
	}{
		{"level1_cli_wins", "en", "zh-CN", "zh-CN", "zh_CN.UTF-8", LangEN},
		{"level2_env_wins", "", "en_US.UTF-8", "zh-CN", "zh_CN.UTF-8", LangEN},
		{"level3_cfg_wins", "", "", "en", "zh_CN.UTF-8", LangEN},
		{"level4_os_zh", "", "", "", "zh_CN.UTF-8", LangZH},
		{"level4_os_en", "", "", "", "en_US.UTF-8", LangEN},
		{"level4_os_zh_hans", "", "", "", "zh-Hans-CN", LangZH},
		{"level5_lang_C_fallback_zh", "", "", "", "C", LangZH},
		{"level5_unknown_fallback_zh", "fr_FR", "ja_JP", "auto", "POSIX", LangZH},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Resolve(tc.cli, tc.env, tc.cfg, tc.osLoc); got != tc.want {
				t.Errorf("Resolve(%q,%q,%q,%q) = %q, want %q", tc.cli, tc.env, tc.cfg, tc.osLoc, got, tc.want)
			}
		})
	}
}

func TestPrescanLangFlag(t *testing.T) {
	if got := PrescanLangFlag([]string{"release", "--lang", "en", "prod", "v1.0.0"}); got != "en" {
		t.Fatalf("expected en, got %q", got)
	}
	if got := PrescanLangFlag([]string{"--lang=zh-CN", "status"}); got != "zh-CN" {
		t.Fatalf("expected zh-CN, got %q", got)
	}
	if got := PrescanLangFlag([]string{"status", "--", "--lang", "en"}); got != "" {
		t.Fatalf("args after -- should be ignored, got %q", got)
	}
}
