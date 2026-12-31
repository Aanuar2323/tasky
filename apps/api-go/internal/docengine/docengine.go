// Package docengine bridges Tasky's existing Python document engine.
package docengine

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const SidecarDir = ".tasky"

var reserved = regexp.MustCompile(`[<>:"|?*\x00-\x1f\x7f]`)
var windowsName = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com\d|lpt\d)(\.|$)`)
var versionName = regexp.MustCompile(`^(.*)-v(\d+)$`)

type Client struct {
	Python, CLIPath string
	Timeout         time.Duration
}
type Source struct {
	Summary *string `json:"summary"`
	AreaID  *string `json:"areaId"`
	ChatID  *string `json:"chatId"`
}
type GenerateArgs struct {
	Type, OutputDir, Filename string
	Data                      any
	Source                    *Source
	Overwrite                 bool
}
type EditArgs struct {
	Type, InputPath, OutputDir, Filename string
	Changes                              any
	Overwrite                            bool
}
type Result struct {
	FilePath string
	Filename string
	Fixes    []string
	Stats    any
}
type Error struct {
	Kind                       string
	ExitCode                   int
	ErrorName, Detail, Message string
}

func (e *Error) Error() string { return e.Message }
func fallbackName(typ string) string {
	var b [4]byte
	if _, e := rand.Read(b[:]); e != nil {
		return fmt.Sprintf("%s-%d.%s", typ, time.Now().UnixNano(), typ)
	}
	return fmt.Sprintf("%s-%s.%s", typ, hex.EncodeToString(b[:]), typ)
}
func SanitizeFilename(name, typ string) string {
	ext := typ
	if !regexp.MustCompile(`^[a-zA-Z0-9]+$`).MatchString(ext) {
		ext = "bin"
	}
	name = strings.ReplaceAll(name, `\`, `/`)
	parts := strings.Split(name, "/")
	name = parts[len(parts)-1]
	name = reserved.ReplaceAllString(name, "_")
	name = strings.Join(strings.Fields(name), " ")
	name = strings.Trim(name, ". \t\r\n")
	if strings.TrimFunc(name, func(r rune) bool { return r == '.' || r == '_' || r == '-' || unicode.IsSpace(r) }) == "" {
		return fallbackName(ext)
	}
	if !strings.HasSuffix(strings.ToLower(name), "."+strings.ToLower(ext)) {
		name += "." + ext
	}
	// JavaScript counts UTF-16 code units; rune truncation guarantees valid UTF-8.
	runes := []rune(name)
	limit := 120 - len([]rune(ext)) - 1
	if len(runes) > 120 && limit > 0 {
		stem := runes[:len(runes)-len([]rune(ext))-1]
		if len(stem) > limit {
			stem = stem[:limit]
		}
		name = strings.TrimRight(string(stem), ". ") + "." + ext
	}
	if windowsName.MatchString(name) {
		name = "_" + name
	}
	return name
}
func DetectFileType(name string) string {
	parts := strings.Split(name, ".")
	ext := strings.ToLower(parts[len(parts)-1])
	switch ext {
	case "docx", "xlsx", "pptx":
		return ext
	}
	return ""
}
func nextVersion(name string, bump int) string {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	n := 2
	if m := versionName.FindStringSubmatch(stem); m != nil {
		stem = m[1]
		if v, e := strconv.Atoi(m[2]); e == nil {
			n = v + 1
		}
	}
	return fmt.Sprintf("%s-v%d%s", stem, n+bump, ext)
}
func writeUnique(dir, name string, data []byte, overwrite bool) (string, error) {
	if overwrite {
		return name, os.WriteFile(filepath.Join(dir, name), data, 0600)
	}
	for i := -1; i < 199; i++ {
		candidate := name
		if i >= 0 {
			candidate = nextVersion(name, i)
		}
		f, e := os.OpenFile(filepath.Join(dir, candidate), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if errors.Is(e, os.ErrExist) {
			continue
		}
		if e != nil {
			return "", e
		}
		_, e = f.Write(data)
		if c := f.Close(); e == nil {
			e = c
		}
		if e != nil {
			os.Remove(filepath.Join(dir, candidate))
			return "", e
		}
		return candidate, nil
	}
	return "", fmt.Errorf("No se encontró un nombre libre para %s", name)
}
func (c Client) run(ctx context.Context, action, format string, payload any) ([]byte, map[string]any, error) {
	if payload == nil {
		payload = map[string]any{}
	}
	input, e := json.Marshal(payload)
	if e != nil {
		return nil, nil, e
	}
	py := c.Python
	if py == "" {
		py = os.Getenv("PYTHON_BIN")
	}
	if py == "" {
		py = "python3"
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 90 * time.Second
		if v, e := strconv.ParseInt(os.Getenv("DOCENGINE_TIMEOUT_MS"), 10, 64); e == nil && v > 0 {
			timeout = time.Duration(v) * time.Millisecond
		}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, py, c.CLIPath, action, format)
	cmd.Stdin = bytes.NewReader(input)
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	env := os.Environ()
	if os.Getenv("PYTHONPATH") == "" {
		env = append(env, "PYTHONPATH="+filepath.Dir(c.CLIPath))
	}
	cmd.Env = append(env, "PYTHONUNBUFFERED=1", "PYTHONIOENCODING=utf-8")
	e = cmd.Run()
	info := lastJSON(stderr.String())
	if ctx.Err() != nil {
		kind := "timeout"
		if errors.Is(ctx.Err(), context.Canceled) {
			kind = "cancelled"
		}
		return nil, nil, &Error{Kind: kind, Message: fmt.Sprintf("docengine %s/%s %s after %dms", action, format, kind, timeout.Milliseconds())}
	}
	if e == nil {
		return out.Bytes(), info, nil
	}
	var exit *exec.ExitError
	if !errors.As(e, &exit) {
		kind := "spawn_error"
		if errors.Is(e, exec.ErrNotFound) || errors.Is(e, os.ErrNotExist) {
			kind = "python_missing"
		}
		return nil, nil, &Error{Kind: kind, Message: "docengine spawn failed: " + e.Error()}
	}
	code := exit.ExitCode()
	name, _ := info["error"].(string)
	if name == "" {
		name = fmt.Sprintf("exit_%d", code)
	}
	detail, _ := info["detail"].(string)
	if detail == "" {
		detail = strings.TrimSpace(stderr.String())
	}
	if len(detail) > 700 {
		detail = detail[:700]
	}
	short := detail
	if len(short) > 400 {
		short = short[:400]
	}
	kind := "docengine_error"
	if code == 4 {
		kind = "schema_error"
		if name == "edit_error" {
			kind = "edit_error"
		}
	}
	return nil, nil, &Error{Kind: kind, ExitCode: code, ErrorName: name, Detail: detail, Message: fmt.Sprintf("docengine %s/%s → %d %s: %s", action, format, code, name, short)}
}
func lastJSON(s string) map[string]any {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		var v map[string]any
		if json.Unmarshal([]byte(lines[i]), &v) == nil && v != nil {
			return v
		}
	}
	return map[string]any{}
}
func (c Client) Generate(ctx context.Context, a GenerateArgs) (Result, error) {
	if DetectFileType("x."+a.Type) != a.Type {
		return Result{}, fmt.Errorf("unsupported document type: %s", a.Type)
	}
	if e := os.MkdirAll(a.OutputDir, 0700); e != nil {
		return Result{}, e
	}
	name := SanitizeFilename(a.Filename, a.Type)
	data := a.Data
	if data == nil {
		data = map[string]any{}
	}
	raw, info, e := c.run(ctx, "generate", a.Type, data)
	if e != nil {
		return Result{}, e
	}
	name, e = writeUnique(a.OutputDir, name, raw, a.Overwrite)
	if e != nil {
		return Result{}, e
	}
	var s Source
	if a.Source != nil {
		s = *a.Source
	}
	_ = WriteSourceSidecar(a.OutputDir, name, map[string]any{"type": a.Type, "filename": name, "summary": s.Summary, "areaId": s.AreaID, "chatId": s.ChatID, "createdAt": time.Now().UTC().Format("2006-01-02T15:04:05.000Z"), "data": data})
	fixes := []string{}
	if f, ok := info["fixes"].([]any); ok {
		for _, v := range f {
			if s, ok := v.(string); ok {
				fixes = append(fixes, s)
			}
		}
	}
	return Result{FilePath: filepath.Join(a.OutputDir, name), Filename: name, Fixes: fixes}, nil
}
func (c Client) Edit(ctx context.Context, a EditArgs) (Result, error) {
	if DetectFileType("x."+a.Type) != a.Type {
		return Result{}, fmt.Errorf("unsupported document type: %s", a.Type)
	}
	if e := os.MkdirAll(a.OutputDir, 0700); e != nil {
		return Result{}, e
	}
	name := a.Filename
	if name == "" {
		name = filepath.Base(a.InputPath)
	}
	name = SanitizeFilename(name, a.Type)
	raw, e := os.ReadFile(a.InputPath)
	if e != nil {
		return Result{}, e
	}
	changes := a.Changes
	if changes == nil {
		changes = map[string]any{}
	}
	buf, info, e := c.run(ctx, "edit", a.Type, map[string]any{"file_base64": base64.StdEncoding.EncodeToString(raw), "changes": changes})
	if e != nil {
		return Result{}, e
	}
	name, e = writeUnique(a.OutputDir, name, buf, a.Overwrite)
	if e != nil {
		return Result{}, e
	}
	stats := info["stats"]
	if stats == nil {
		stats = map[string]any{}
	}
	return Result{FilePath: filepath.Join(a.OutputDir, name), Filename: name, Stats: stats}, nil
}
func WriteSourceSidecar(dir, name string, sidecar any) error {
	ext := strings.TrimPrefix(filepath.Ext(name), ".")
	if ext == "" {
		ext = "bin"
	}
	name = SanitizeFilename(name, ext)
	dir = filepath.Join(dir, SidecarDir)
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	raw, e := json.Marshal(sidecar)
	if e != nil {
		return e
	}
	return os.WriteFile(filepath.Join(dir, name+".json"), raw, 0600)
}
func ReadSourceSidecar(dir, name string) map[string]any {
	ext := strings.TrimPrefix(filepath.Ext(name), ".")
	if ext == "" {
		ext = "bin"
	}
	name = SanitizeFilename(name, ext)
	raw, e := os.ReadFile(filepath.Join(dir, SidecarDir, name+".json"))
	if e != nil {
		return nil
	}
	var v map[string]any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	return v
}
