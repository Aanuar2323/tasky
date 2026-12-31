package docengine

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestNames(t *testing.T) {
	for _, tt := range []struct{ in, typ, want string }{{`../../hola?.txt`, "docx", "hola_.txt.docx"}, {`C:\\dir\\CON`, "xlsx", "_CON.xlsx"}, {"Informe-v2.docx", "docx", "Informe-v2.docx"}} {
		if got := SanitizeFilename(tt.in, tt.typ); got != tt.want {
			t.Errorf("%q: %q", tt.in, got)
		}
	}
	if nextVersion("a-v3.docx", 0) != "a-v4.docx" || DetectFileType("A.PPTX") != "pptx" {
		t.Fatal("bad version/type")
	}
}
func TestConcurrentWriteAndSidecar(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	names := make(chan string, 30)
	errs := make(chan error, 30)
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, e := writeUnique(dir, "x.docx", []byte("x"), false)
			if e != nil {
				errs <- e
				return
			}
			names <- n
		}()
	}
	wg.Wait()
	close(names)
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}
	seen := map[string]bool{}
	for n := range names {
		if seen[n] {
			t.Fatal("duplicate", n)
		}
		seen[n] = true
	}
	if len(seen) != 30 {
		t.Fatal(len(seen))
	}
	if e := WriteSourceSidecar(dir, "../x.docx", map[string]any{"data": "ok"}); e != nil {
		t.Fatal(e)
	}
	if ReadSourceSidecar(dir, "x.docx")["data"] != "ok" {
		t.Fatal("sidecar")
	}
}
func TestCLIErrorAndTimeout(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "cli.py")
	if e := os.WriteFile(script, []byte("import sys, time\nif sys.argv[1] == 'generate':\n print('warning',file=sys.stderr);print('{\"error\":\"empty_payload\",\"detail\":\"empty\"}',file=sys.stderr);sys.exit(4)\ntime.sleep(2)\n"), 0600); e != nil {
		t.Fatal(e)
	}
	c := Client{CLIPath: script, Timeout: 100 * time.Millisecond}
	_, _, e := c.run(context.Background(), "generate", "docx", nil)
	var de *Error
	if !errors.As(e, &de) || de.Kind != "schema_error" || de.ErrorName != "empty_payload" {
		t.Fatal(e)
	}
	_, _, e = c.run(context.Background(), "edit", "docx", nil)
	if !errors.As(e, &de) || de.Kind != "timeout" {
		t.Fatal(e)
	}
	c.Python = "/missing-python-test"
	_, _, e = c.run(context.Background(), "edit", "docx", nil)
	if !errors.As(e, &de) || de.Kind != "python_missing" {
		t.Fatal(e)
	}
}
func TestRealEngine(t *testing.T) {
	cli, e := filepath.Abs("../../../api/docengine/cli.py")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(cli); e != nil {
		t.Skip("Python engine unavailable")
	}
	c := Client{CLIPath: cli, Timeout: 30 * time.Second}
	dir := t.TempDir()
	for _, tt := range []struct {
		typ  string
		data any
	}{{"docx", map[string]any{"sections": []any{map[string]any{"type": "paragraph", "text": "Hola mundo"}}}}, {"xlsx", map[string]any{"sheets": []any{map[string]any{"title": "Hoja", "headers": []string{"Nombre"}, "rows": [][]string{{"Ana"}}}}}}, {"pptx", map[string]any{"slides": []any{map[string]any{"title": "Hola"}}}}} {
		t.Run(tt.typ, func(t *testing.T) {
			res, e := c.Generate(context.Background(), GenerateArgs{Type: tt.typ, OutputDir: dir, Filename: "reporte", Data: tt.data})
			if e != nil {
				t.Fatal(e)
			}
			z, e := zip.OpenReader(res.FilePath)
			if e != nil {
				t.Fatal(e)
			}
			z.Close()
			if ReadSourceSidecar(dir, res.Filename) == nil {
				t.Fatal("missing metadata")
			}
			edited, e := c.Edit(context.Background(), EditArgs{Type: tt.typ, InputPath: res.FilePath, OutputDir: dir, Changes: map[string]any{}})
			if e != nil {
				t.Fatal(e)
			}
			if !strings.Contains(edited.Filename, "-v2.") {
				t.Fatal(edited.Filename)
			}
			z, e = zip.OpenReader(edited.FilePath)
			if e != nil {
				t.Fatal(e)
			}
			z.Close()
		})
	}
	_, e = c.Generate(context.Background(), GenerateArgs{Type: "docx", OutputDir: dir, Data: map[string]any{}})
	var de *Error
	if !errors.As(e, &de) || de.Kind != "schema_error" {
		t.Fatal(fmt.Sprintf("unexpected: %v", e))
	}
}

func TestRealDocxEditChangesContent(t *testing.T) {
	cli, _ := filepath.Abs("../../../api/docengine/cli.py")
	c := Client{CLIPath: cli, Timeout: 30 * time.Second}
	dir := t.TempDir()
	generated, err := c.Generate(context.Background(), GenerateArgs{Type: "docx", OutputDir: dir, Filename: "doc", Data: map[string]any{"sections": []any{map[string]any{"type": "paragraph", "text": "Hola mundo"}}}})
	if err != nil {
		t.Fatal(err)
	}
	edited, err := c.Edit(context.Background(), EditArgs{Type: "docx", InputPath: generated.FilePath, OutputDir: dir, Changes: map[string]any{"replace": []any{map[string]any{"find": "mundo", "replace": "equipo"}}}})
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(edited.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	for _, f := range z.File {
		if f.Name == "word/document.xml" {
			r, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			b, err := io.ReadAll(r)
			r.Close()
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(b), "equipo") || strings.Contains(string(b), "mundo") {
				t.Fatal("replacement missing")
			}
			return
		}
	}
	t.Fatal("document.xml missing")
}
