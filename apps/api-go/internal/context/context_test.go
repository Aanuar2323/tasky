package context

import (
	"reflect"
	"testing"
)

func TestJSFixtures(t *testing.T) {
	b := PlanBudget(8192, 2048, 0, 3500)
	want := Budget{5888, 2048, 3500, Sections{238, 95, 716, 525, 814}}
	if b != want {
		t.Fatalf("budget %#v", b)
	}
	if s := TruncateToTokens("hola mundo esto es una prueba muy larga", 4); s != "h\n…[recortado]" {
		t.Fatalf("truncate %q", s)
	}
	if got := Tokenize("Vacaciones, canción, árboles y reuniones!"); !reflect.DeepEqual(got, []string{"vacacion", "cancion", "arbol", "reunion"}) {
		t.Fatal(got)
	}
	chunks := ChunkText("uno dos tres cuatro. Cinco seis siete.\n\nOtro párrafo.", 22, 5)
	if !reflect.DeepEqual(chunks, []Chunk{{0, "uno dos tres cuatro."}, {1, "Cinco seis siete."}, {2, "iete.\n\nOtro párrafo."}}) {
		t.Fatalf("chunks %#v", chunks)
	}
	idx := BuildIndex([]Document{{ID: "a", Path: "reglas/vacaciones.md", Text: "Política de vacaciones anuales."}, {ID: "b", Path: "contrato.md", Text: "Las vacaciones son pagadas."}}, 1200, 150)
	results := Search(idx, "vacaciones", 8, 3)
	if len(results) != 2 || results[0].Score != 1.6685 || results[1].Score != .1986 {
		t.Fatalf("results %#v", results)
	}
	m, d := FitHistory([]Message{{Role: "user", Content: "hola"}, {Role: "assistant", Content: "bien"}, {Role: "assistant", Content: "gracias"}, {Role: "user", Content: "adios"}}, 100)
	if d != 0 || len(m) != 3 || m[1].Content != "bien\n\ngracias" {
		t.Fatalf("history %#v %d", m, d)
	}
}
func TestRulesPreviewAndExtraction(t *testing.T) {
	if got := RenderActiveRules("### Primera\n- Activa\n`enabled`\n### Segunda\n- Oculta\n`disabled`", nil); got != "- Primera: Activa" {
		t.Fatal(got)
	}
	for _, p := range []string{"../files/a.md", "files/.secret", "files/rules(ajkwygebfickuvaulwakfjbscfa).md"} {
		if IsPreviewablePath(p) {
			t.Fatal(p)
		}
	}
	if !IsPreviewablePath("files/a.md") {
		t.Fatal("valid path rejected")
	}
	if ExtractTextFromBuffer([]byte("\xef\xbb\xbfhola"), "test.txt") != "hola" {
		t.Fatal("BOM")
	}
	if KindOf("foo.XLSX") != "xlsx" {
		t.Fatal("xlsx")
	}
}
