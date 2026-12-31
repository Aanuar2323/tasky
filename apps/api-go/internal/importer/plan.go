package importer

import (
	"crypto/sha256"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"
)

type ResultCounts struct {
	Created   int `json:"proyectosCreados"`
	Chats     int `json:"chatsImportados"`
	Manifests int `json:"manifiestosImportados"`
	Objects   int `json:"objetosComprobados"`
}
type Result struct {
	Mode      string       `json:"modo"`
	Blocked   bool         `json:"bloqueado"`
	Inventory Counts       `json:"inventario"`
	Issues    []Issue      `json:"incidencias"`
	Result    ResultCounts `json:"resultado"`
}

func goodName(v any) bool {
	s, ok := v.(string)
	return ok && len(s) > 0 && len(utf16.Encode([]rune(s))) <= 120
}
func validOptionalID(m map[string]any, k string) bool {
	v, ok := m[k]
	return !ok || validID.MatchString(str(v))
}
func validPinned(m map[string]any) bool {
	v, ok := m["pinned"]
	if !ok {
		return true
	}
	_, ok = v.(bool)
	return ok
}
func strictCatalog(m map[string]any) string {
	a := array(m["areas"])
	if a == nil {
		return "catalogo_malformado"
	}
	ids := map[string]bool{}
	for _, v := range a {
		x, _ := v.(map[string]any)
		id := str(x["id"])
		cs := array(x["chats"])
		if !validID.MatchString(id) || ids[id] || !goodName(x["name"]) || cs == nil || !validPinned(x) {
			return "area_invalida"
		}
		ids[id] = true
		seen := map[string]bool{}
		for _, v := range cs {
			c, _ := v.(map[string]any)
			id := str(c["id"])
			if !validID.MatchString(id) || seen[id] || !goodName(c["name"]) || !validPinned(c) {
				return "chat_invalido"
			}
			seen[id] = true
		}
		if !validOptionalID(x, "activeChatId") {
			return "seleccion_chat_invalida"
		}
	}
	if !validOptionalID(m, "activeAreaId") {
		return "seleccion_area_invalida"
	}
	return ""
}
func strictSummary(m map[string]any) bool {
	if _, ok := m["text"].(string); !ok {
		return false
	}
	for k, v := range m {
		switch k {
		case "text":
		case "uptoTs":
			if v != nil {
				n, ok := v.(float64)
				if !ok || math.Abs(n) > 9007199254740991 || math.Trunc(n) != n {
					return false
				}
			}
		case "updatedAt":
			if v != nil {
				s := str(v)
				t, e := time.Parse(time.RFC3339Nano, s)
				if e != nil || t.UTC().Format("2006-01-02T15:04:05.000Z") != s {
					return false
				}
			}
		default:
			return false
		}
	}
	return true
}

// Preflight never initializes network adapters. Apply must be explicitly refused
// until ownership and destination checks are implemented in the Go importer.
func Migrar(root string, apply, backupConfirmed bool) (Result, error) {
	if apply && !backupConfirmed {
		return Result{}, errors.New("respaldo_no_confirmado")
	}
	i, e := Inventariar(root)
	if e != nil {
		return Result{}, e
	}
	r := Result{Mode: "simulacion", Blocked: len(i.Issues) > 0, Inventory: i.Totals, Issues: i.Issues}
	if apply {
		r.Mode = "aplicacion"
		r.Blocked = true
		r.Issues = append(r.Issues, Issue{Kind: "aplicacion_go_no_habilitada"})
		return r, nil
	}
	if r.Blocked {
		return r, nil
	}
	users := filepath.Join(root, "users")
	ds, e := os.ReadDir(users)
	if e != nil {
		return r, e
	}
	for _, d := range ds {
		if d.Name() != "default" && (d.IsDir() || d.Type()&os.ModeSymlink != 0) {
			r.Blocked = true
			r.Issues = append(r.Issues, Issue{Kind: "cuenta_local_no_reconocida", Source: "usuarios"})
			return r, nil
		}
	}
	base := filepath.Join(users, "default", "projects")
	ps, e := os.ReadDir(base)
	if e != nil {
		return r, e
	}
	n := 0
	for _, d := range ps {
		if !d.IsDir() {
			continue
		}
		n++
		kind := strictProject(filepath.Join(base, d.Name()), i.Projects[n-1])
		if kind != "" {
			r.Blocked = true
			r.Issues = append(r.Issues, Issue{Kind: kind, Project: n})
		}
	}
	return r, nil
}
func strictProject(root string, p Project) string {
	i := Inventory{}
	files := 0
	summaries := 0
	messages := 0
	// Validate and hash workspace files without persisting names, bytes, or digests.
	e := filepath.WalkDir(root, func(full string, d os.DirEntry, e error) error {
		if e != nil {
			return errors.New("proyecto_no_accesible")
		}
		rel, _ := filepath.Rel(root, full)
		if rel == "." {
			return nil
		}
		rel = filepath.ToSlash(rel)
		parts := strings.Split(rel, "/")
		if d.Type()&os.ModeSymlink != 0 {
			return errors.New("enlace_omitido")
		}
		for _, part := range parts {
			if credential.MatchString(part) {
				return errors.New("archivo_sensible_excluido")
			}
			if strings.Contains(part, "\\") {
				return errors.New("ruta_no_migrable")
			}
		}
		if len(parts) == 1 {
			ok := rel == "chat" || rel == "rules.md"
			for _, dir := range workDirs {
				ok = ok || rel == dir
			}
			if !ok {
				return errors.New("proyecto_no_reconocido")
			}
			if rel != "rules.md" && !d.IsDir() {
				return errors.New("proyecto_no_reconocido")
			}
		}
		if parts[0] == "chat" && len(parts) > 1 && parts[1] != "areas" && rel != "chat/history.jsonl" {
			return errors.New("historial_no_reconocido")
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return errors.New("archivo_no_regular")
		}
		if rel == "info/areas.json" || rel == "info/name.txt" {
			return nil
		}
		if parts[0] == "chat" && len(parts) > 1 && parts[1] == "areas" {
			b, ok := i.read(full, Issue{}, true)
			if !ok {
				return errors.New("proyecto_no_accesible")
			}
			if strings.HasSuffix(rel, ".summary.json") {
				if !strictSummary(object(b)) {
					return errors.New("resumen_malformado")
				}
				summaries++
			} else if strings.HasSuffix(rel, ".jsonl") {
				for _, line := range strings.Split(string(b), "\n") {
					if strings.TrimSpace(line) == "" {
						continue
					}
					m := object([]byte(line))
					role := str(m["role"])
					if role != "user" && role != "assistant" && role != "system" {
						return errors.New("mensaje_malformado")
					}
					messages++
				}
			} else {
				return errors.New("historial_no_reconocido")
			}
			return nil
		}
		f, e := openRegular(full)
		if e != nil {
			return errors.New("proyecto_no_accesible")
		}
		_, e = io.Copy(sha256.New(), f)
		f.Close()
		if e != nil {
			return errors.New("proyecto_no_accesible")
		}
		files++
		return nil
	})
	if e != nil {
		return e.Error()
	}
	b, ok := i.read(filepath.Join(root, "info", "areas.json"), Issue{}, true)
	if !ok {
		return "proyecto_no_accesible"
	}
	if kind := strictCatalog(object(b)); kind != "" {
		return kind
	}
	if b, ok := i.read(filepath.Join(root, "info", "name.txt"), Issue{}, false); ok && len(b) > 0 && !goodName(string(b)) {
		return "nombre_proyecto_invalido"
	}
	if files != p.Files || summaries != p.Summaries || messages != p.Messages {
		return "inventario_no_coincide"
	}
	return ""
}
