package chat

import (
	cx "github.com/Aanuar2323/tasky/apps/api-go/internal/context"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/docengine"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestContextRankingAndCurrentAttachmentExclusion(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(root, rel)
		if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(p, []byte(content), 0600); e != nil {
			t.Fatal(e)
		}
	}
	write("ai/layer2/areas/a/context.txt", "Contexto del área")
	write("files/uploads/a/c/current.txt", "NO DUPLICAR")
	write("files/uploads/a/c/previous.txt", "Adjunto anterior")
	write("files/uploads/b/c/secret.txt", "OTRA AREA")
	write("files/generated/old.docx", "synthetic")
	write("files/generated/new.docx", "synthetic")
	dir := filepath.Join(root, "files/generated")
	for _, v := range []struct{ name, date string }{{"old.docx", "2026-01-01T00:00:00Z"}, {"new.docx", "2026-12-30T00:00:00Z"}} {
		if e := docengine.WriteSourceSidecar(dir, v.name, Object{"filename": v.name, "areaId": "a", "createdAt": v.date, "summary": "Documento"}); e != nil {
			t.Fatal(e)
		}
	}
	d := legacyDeps{root: root}
	sections := d.contextFiles(TurnRequest{Area: "a", Chat: "c"}, cx.Budget{Sections: cx.Sections{Retrieval: 1000, Generated: 1000}}, "contexto", map[string]bool{"files/uploads/a/c/current.txt": true})
	if strings.Contains(sections.FileIndex, "current.txt") || strings.Contains(sections.Snippets, "NO DUPLICAR") || strings.Contains(sections.Snippets, "OTRA AREA") {
		t.Fatalf("context leak %+v", sections)
	}
	if !strings.Contains(sections.Snippets, "Contexto del área") || !strings.Contains(sections.Snippets, "Adjunto anterior") || strings.Index(sections.Generated, "new.docx") > strings.Index(sections.Generated, "old.docx") {
		t.Fatalf("missing/unsorted %+v", sections)
	}
}
