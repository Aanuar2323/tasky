package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScaffoldAndFileOperations(t *testing.T) {
	root := filepath.Join(t.TempDir(), "p")
	c := InitialProjectCatalog()
	if len(c.Areas) != 3 || c.ActiveAreaID != "a1" {
		t.Fatal(c)
	}
	if e := EnsureProjectScaffold(root, c); e != nil {
		t.Fatal(e)
	}
	for _, rel := range []string{"rules.md", "ai/layer1/00-role-and-flow.md", "ai/layer2/summary.md", "ai/layer3/qa.md", "ai/layer2/areas/a1/" + AreaSummaryFile, "ai/layer2/areas/a2/" + AreaRulesFile} {
		if _, e := ReadTextFile(root, rel); e != nil {
			t.Fatal(rel, e)
		}
	}
	if _, e := os.Stat(filepath.Join(root, "info", "areas.json")); !os.IsNotExist(e) {
		t.Fatal("catalog persisted locally")
	}
	if e := WriteTextFile(root, "rules.md", "changed"); e != nil {
		t.Fatal(e)
	}
	if e := EnsureProjectScaffold(root, c); e != nil {
		t.Fatal(e)
	}
	if got, e := ReadTextFile(root, "rules.md"); e != nil || got != "changed" {
		t.Fatal(got, e)
	}
	if e := WriteTextFile(root, "tasks/inbox/test.md", "test"); e != nil {
		t.Fatal(e)
	}
	if e := MovePath(root, "tasks/inbox/test.md", "tasks/history/test.md"); e != nil {
		t.Fatal(e)
	}
	if e := DeletePath(root, "tasks/history/test.md"); e != nil {
		t.Fatal(e)
	}
	if entries, e := ListDir(root, ""); e != nil || len(entries) == 0 || entries[len(entries)-1].Name != "rules.md" {
		t.Fatal(entries, e)
	}
}
func TestCachePathAndUpload(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "secret"), []byte("unchanged"), 0600)
	os.Symlink(outside, filepath.Join(root, "files"))
	if _, e := ReadTextFile(root, "files/secret"); e == nil {
		t.Fatal("symlink read")
	}
	if e := WriteTextFile(root, "files/secret", "changed"); e == nil {
		t.Fatal("symlink write")
	}
	if e := DeletePath(root, "files"); e == nil {
		t.Fatal("symlink delete")
	}
	if e := WriteTextFile(root, "files/../rules.md", "x"); e == nil {
		t.Fatal("traversal")
	}
	if e := DeletePath(root, ""); e == nil {
		t.Fatal("delete root")
	}
	if e := WriteTextFile(root, "info/areas.json", "x"); e == nil {
		t.Fatal("catalog overwrite")
	}
	if got, _ := os.ReadFile(filepath.Join(outside, "secret")); string(got) != "unchanged" {
		t.Fatal("outside changed")
	}
	os.Remove(filepath.Join(root, "files"))
	for i, want := range []string{"doc_.txt", "doc_-2.txt"} {
		got, e := SaveUploadedFile(root, "", "../doc?.txt", []byte("test"), "text/plain")
		if e != nil || got.Name != want || got.Type == nil || got.Size != 4 {
			t.Fatal(i, got, e)
		}
	}
	if _, e := SaveUploadedFile(root, "files/../tasks", "x", nil, ""); e == nil {
		t.Fatal("invalid upload dir")
	}
	if got := SanitizeName(strings.Repeat("x", 130)+".pdf", ""); len(got) != 120 || !strings.HasSuffix(got, ".pdf") {
		t.Fatal(got)
	}
}
