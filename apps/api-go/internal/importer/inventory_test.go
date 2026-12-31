package importer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func fixture(t *testing.T) string {
	t.Helper()
	r := t.TempDir()
	p := filepath.Join(r, "users/default/projects/p")
	for rel, body := range map[string]string{"info/areas.json": `{"areas":[{"id":"a","name":"Area","chats":[{"id":"c","name":"Chat"}],"activeChatId":"c"}],"activeAreaId":"a"}`, "info/name.txt": "Tasky", "chat/areas/a/c.jsonl": `{"role":"user","attachments":[{"path":"files/a.txt"}]}` + "\n", "chat/areas/a/c.summary.json": `{"text":"private","uptoTs":1}`, "files/a.txt": "example", "rules.md": "rules"} {
		f := filepath.Join(p, rel)
		os.MkdirAll(filepath.Dir(f), 0700)
		if e := os.WriteFile(f, []byte(body), 0600); e != nil {
			t.Fatal(e)
		}
	}
	return r
}
func TestDryRunRepeatAndNoData(t *testing.T) {
	root := fixture(t)
	a, e := Inventariar(root)
	if e != nil || len(a.Issues) != 0 || a.Totals != (Counts{Projects: 1, Areas: 1, Chats: 1, Logs: 1, Messages: 1, Summaries: 1, Files: 2}) {
		t.Fatal(a, e)
	}
	r, e := Migrar(root, false, false)
	if e != nil || r.Blocked {
		t.Fatal(r, e)
	}
	r2, e := Migrar(root, false, false)
	if e != nil || !reflect.DeepEqual(r, r2) {
		t.Fatal(r, r2, e)
	}
	b, _ := json.Marshal(r)
	for _, x := range []string{root, "private", "a.txt"} {
		if strings.Contains(string(b), x) {
			t.Fatal("leaked content")
		}
	}
	r, e = Migrar(root, true, true)
	if e != nil || !r.Blocked {
		t.Fatal(r, e)
	}
	if _, e = Migrar(root, true, false); e == nil {
		t.Fatal("backup required")
	}
}
func TestUnsafeSourceAndUnknownOwnership(t *testing.T) {
	root := fixture(t)
	os.MkdirAll(filepath.Join(root, "users/other"), 0700)
	r, e := Migrar(root, false, false)
	if e != nil || !r.Blocked || r.Issues[0].Kind != "cuenta_local_no_reconocida" {
		t.Fatal(r, e)
	}
	os.Remove(filepath.Join(root, "users/other"))
	p := filepath.Join(root, "users/default/projects/p/files")
	os.WriteFile(filepath.Join(p, ".env"), []byte("not a real secret"), 0600)
	r, e = Migrar(root, false, false)
	if e != nil || !r.Blocked || r.Issues[0].Kind != "archivo_sensible_excluido" {
		t.Fatal(r, e)
	}
	os.Remove(filepath.Join(p, ".env"))
	other := t.TempDir()
	os.Symlink(other, filepath.Join(p, "link"))
	r, e = Migrar(root, false, false)
	if e != nil || !r.Blocked {
		t.Fatal(r, e)
	}
	link := filepath.Join(t.TempDir(), "root")
	os.Symlink(root, link)
	if _, e = Inventariar(link); e == nil {
		t.Fatal("accepted symlink root")
	}
}
