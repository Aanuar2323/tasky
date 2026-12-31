package context

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestNodeGeneratedFixtures(t *testing.T) {
	for _, kind := range []string{"docx", "xlsx", "pptx"} {
		t.Run(kind, func(t *testing.T) {
			file, e := os.ReadFile("testdata/fixture." + kind)
			if e != nil {
				t.Fatal(e)
			}
			expected, e := os.ReadFile("testdata/" + kind + ".json")
			if e != nil {
				t.Fatal(e)
			}
			var w struct {
				Preview any    `json:"preview"`
				Text    string `json:"text"`
			}
			if e = json.Unmarshal(expected, &w); e != nil {
				t.Fatal(e)
			}
			p := BuildPreviewFromBuffer(file, "fixture."+kind)
			b, _ := json.Marshal(p)
			var actual any
			_ = json.Unmarshal(b, &actual)
			if !reflect.DeepEqual(actual, w.Preview) {
				t.Errorf("preview got %s; want %v", b, w.Preview)
			}
			if actual := ExtractTextFromBuffer(file, "fixture."+kind); actual != w.Text {
				t.Errorf("text got %q; want %q", actual, w.Text)
			}
		})
	}
}
