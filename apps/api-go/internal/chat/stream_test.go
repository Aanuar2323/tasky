package chat

import (
	"strings"
	"testing"
)

func TestMarkerFilter(t *testing.T) {
	for _, tc := range []struct {
		chunks []string
		want   string
	}{{[]string{"Hola ", "```task", "y-file\n{\"secret\":1}\n```", " listo"}, "Hola  listo"}, {[]string{"<tool", "_call>secret</tool_call>", "OK"}, "OK"}, {[]string{" ", "{\"data\":1}"}, ""}, {[]string{"<|python_tag|>secret"}, ""}} {
		f := markerFilter{}
		var got strings.Builder
		for _, chunk := range tc.chunks {
			got.WriteString(f.push(chunk))
		}
		got.WriteString(f.flush())
		if got.String() != tc.want {
			t.Fatalf("%q != %q", got.String(), tc.want)
		}
	}
}

func TestInlineToolMarker(t *testing.T) {
	f := markerFilter{}
	var out strings.Builder
	for _, ch := range []string{"Genero.\n", "{\"na", "me\":\"read_file\",\"arguments\":{\"path\":\"files/a\"}}", " Fin"} {
		out.WriteString(f.push(ch))
	}
	out.WriteString(f.flush())
	if strings.Contains(out.String(), "read_file") || !strings.Contains(out.String(), "Fin") {
		t.Fatal(out.String())
	}
	f = markerFilter{}
	out.Reset()
	for _, ch := range []string{"Ejemplo ", "{\"a\":", "1}"} {
		out.WriteString(f.push(ch))
	}
	out.WriteString(f.flush())
	if out.String() != "Ejemplo {\"a\":1}" {
		t.Fatal(out.String())
	}
}
