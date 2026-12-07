package state

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/git-slate/git-slate/core/config"
	slateerr "github.com/git-slate/git-slate/core/errors"
	"github.com/git-slate/git-slate/core/redact"
)

// HistoryRecord represents one TAB-separated line in remote .git-slate/history.log.
// Columns: time \t publisher \t action \t tag \t sha \t result
type HistoryRecord struct {
	Time      string `json:"time"`
	Publisher string `json:"publisher"`
	Action    string `json:"action"` // release | rollback | adopt
	Tag       string `json:"tag"`
	SHA       string `json:"sha"`
	Result    string `json:"result"` // success | failed-before-switch | failed-after-switch-rolled-back | rollback-failed
}

var (
	reTag    = regexp.MustCompile(`^[A-Za-z0-9._/@+-]{1,128}$`)
	reSHA    = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
	reAction = regexp.MustCompile(`^(release|rollback|adopt)$`)
	reResult = regexp.MustCompile(`^(success|failed-before-switch|failed-after-switch-rolled-back|rollback-failed)$`)
)

// SanitizePublisher validates and cleans a publisher string before writing to history.log.
// Allowed: letters (incl. CJK), digits, space, and safe symbols . _ - @ < > ( ) : /
// Strips control chars and newlines, enforces max length of 64 runes.
func SanitizePublisher(raw string) (string, error) {
	var b strings.Builder
	count := 0
	for _, r := range strings.TrimSpace(raw) {
		if r == '\n' || r == '\r' || r == '\t' || unicode.IsControl(r) {
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || strings.ContainsRune("._-@<>():/", r) {
			if count >= 64 {
				break
			}
			b.WriteRune(r)
			count++
		}
	}
	res := strings.TrimSpace(b.String())
	if res == "" {
		return "", slateerr.New(slateerr.CodeHardNoIdentity, slateerr.ExitHardCheckFailed,
			"发布者署名无效", "清洗后的发布者署名为空",
			"请通过 git config user.name \"你的名字\" 设置有效署名", nil)
	}
	return res, nil
}

// FormatHistoryLine validates all fields and produces a single TAB-separated line without newline.
func FormatHistoryLine(rec HistoryRecord) (string, error) {
	pub, err := SanitizePublisher(rec.Publisher)
	if err != nil {
		return "", err
	}
	if !reAction.MatchString(rec.Action) {
		return "", slateerr.New(slateerr.CodeHardInvalidParam, slateerr.ExitHardCheckFailed,
			"非法动作类型", fmt.Sprintf("action=%q", rec.Action), "", nil)
	}
	if !reTag.MatchString(rec.Tag) {
		return "", slateerr.New(slateerr.CodeHardInvalidParam, slateerr.ExitHardCheckFailed,
			"非法标签名", fmt.Sprintf("tag=%q", rec.Tag), "", nil)
	}
	if rec.SHA != "-" && !reSHA.MatchString(rec.SHA) {
		return "", slateerr.New(slateerr.CodeHardInvalidParam, slateerr.ExitHardCheckFailed,
			"非法提交 SHA", fmt.Sprintf("sha=%q", rec.SHA), "", nil)
	}
	if !reResult.MatchString(rec.Result) {
		return "", slateerr.New(slateerr.CodeHardInvalidParam, slateerr.ExitHardCheckFailed,
			"非法终态值", fmt.Sprintf("result=%q", rec.Result), "", nil)
	}
	ts := rec.Time
	if ts == "" {
		ts = time.Now().Format(time.RFC3339)
	}
	ts = strings.ReplaceAll(strings.ReplaceAll(ts, "\t", " "), "\n", "")
	return strings.Join([]string{ts, pub, rec.Action, rec.Tag, rec.SHA, rec.Result}, "\t"), nil
}

// ParseHistoryLog parses the plain-text TAB-separated history.log content.
func ParseHistoryLog(content string) []HistoryRecord {
	lines := strings.Split(strings.TrimSpace(content), "\n")
	out := make([]HistoryRecord, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) < 6 {
			continue
		}
		out = append(out, HistoryRecord{
			Time:      cols[0],
			Publisher: cols[1],
			Action:    cols[2],
			Tag:       cols[3],
			SHA:       cols[4],
			Result:    cols[5],
		})
	}
	return out
}

// CachedStatus stores the last known version for an unreachable target in the user-level directory.
// Never stores secrets, private keys, or origin URLs.
type CachedStatus struct {
	Target    string `json:"target"`
	Env       string `json:"env"`
	Network   string `json:"network,omitempty"`
	Tag       string `json:"tag"`
	SHA       string `json:"sha"`
	UpdatedAt string `json:"updated_at"`
}

// StatusCache manages user-level last-known target states.
type StatusCache struct {
	path string
	data map[string]CachedStatus
}

// CacheKey builds a credential-free key for a target.
func CacheKey(env, targetName, sshAddr, base string) string {
	return fmt.Sprintf("%s|%s|%s|%s", env, targetName, sshAddr, base)
}

// LoadStatusCache loads the user-level status cache from disk.
func LoadStatusCache(customPath string) (*StatusCache, error) {
	p := customPath
	if p == "" {
		dir, err := config.UserDataDir()
		if err != nil {
			return nil, err
		}
		p = filepath.Join(dir, "status-cache.json")
	}
	sc := &StatusCache{
		path: p,
		data: make(map[string]CachedStatus),
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return sc, nil
		}
		return sc, err
	}
	_ = json.Unmarshal(raw, &sc.data)
	return sc, nil
}

// Get retrieves a cached entry if present.
func (sc *StatusCache) Get(key string) (CachedStatus, bool) {
	if sc == nil {
		return CachedStatus{}, false
	}
	v, ok := sc.data[key]
	return v, ok
}

// Set updates an entry in memory (call Save to persist).
func (sc *StatusCache) Set(key string, cs CachedStatus) {
	if sc == nil {
		return
	}
	if cs.UpdatedAt == "" {
		cs.UpdatedAt = time.Now().Format(time.RFC3339)
	}
	sc.data[key] = cs
}

// Save writes the status cache to disk with 0600 permissions.
func (sc *StatusCache) Save() error {
	if sc == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(sc.path), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(sc.data, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(sc.path, raw, 0o600)
}

// Clear deletes the local status cache file.
func ClearStatusCache(customPath string) error {
	p := customPath
	if p == "" {
		dir, err := config.UserDataDir()
		if err != nil {
			return err
		}
		p = filepath.Join(dir, "status-cache.json")
	}
	err := os.Remove(p)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// AuditEntry is a redacted local audit log entry appended as JSONL.
type AuditEntry struct {
	Time      string `json:"time"`
	Publisher string `json:"publisher"`
	Action    string `json:"action"`
	Env       string `json:"env,omitempty"`
	Target    string `json:"target,omitempty"`
	Tag       string `json:"tag,omitempty"`
	Result    string `json:"result"`
	Detail    string `json:"detail,omitempty"`
}

// AppendLocalAudit appends a redacted audit entry to os.UserConfigDir()/git-slate/audit.log.
func AppendLocalAudit(entry AuditEntry) error {
	dir, err := config.UserDataDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if entry.Time == "" {
		entry.Time = time.Now().Format(time.RFC3339)
	}
	entry.Detail = redact.Text(entry.Detail)
	raw, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, "audit.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(raw, '\n'))
	return err
}
