// Package importer performs read-only preflight for legacy Tasky exports.
// It deliberately refuses applying plans until verified ownership migration exists.
package importer

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

type Counts struct {
	Projects  int `json:"proyectos"`
	Areas     int `json:"areas"`
	Chats     int `json:"chats"`
	Logs      int `json:"chatsConHistorial"`
	Messages  int `json:"mensajes"`
	Summaries int `json:"resumenesChat"`
	Files     int `json:"archivos"`
}
type Project struct {
	Number int `json:"proyecto"`
	Counts
}
type Issue struct {
	Kind      string `json:"tipo"`
	Project   int    `json:"proyecto,omitempty"`
	Source    string `json:"origen,omitempty"`
	Area      int    `json:"posicionArea,omitempty"`
	Chat      int    `json:"posicionChat,omitempty"`
	Directory int    `json:"posicionDirectorio,omitempty"`
	File      int    `json:"posicionArchivo,omitempty"`
	Line      int    `json:"linea,omitempty"`
}
type Inventory struct {
	Version  int       `json:"version"`
	Totals   Counts    `json:"totales"`
	Projects []Project `json:"proyectos"`
	Issues   []Issue   `json:"incidencias"`
}

var validID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var credential = regexp.MustCompile(`(?i)^(?:\.env(?:\..*)?|\.npmrc|\.git-credentials|(?:id_rsa|id_ed25519)(?:\.pub)?|credentials(?:\.json)?|user-config\.json|.*\.(?:pem|key|p12|pfx))$`)

func (i *Inventory) issue(kind string, ctx Issue) { ctx.Kind = kind; i.Issues = append(i.Issues, ctx) }
func accessible(root string) error {
	p, e := filepath.Abs(root)
	if e != nil {
		return e
	}
	current := string(filepath.Separator)
	for _, part := range strings.Split(strings.TrimPrefix(p, current), current) {
		if part == "" {
			continue
		}
		current = filepath.Join(current, part)
		info, e := os.Lstat(current)
		if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("almacenamiento_no_accesible")
		}
	}
	return nil
}
func (i *Inventory) entries(dir string, ctx Issue, required bool) []os.DirEntry {
	m, e := os.Lstat(dir)
	if os.IsNotExist(e) {
		if required {
			i.issue("directorio_ausente", ctx)
		}
		return nil
	}
	if e != nil {
		i.issue("directorio_ilegible", ctx)
		return nil
	}
	if m.Mode()&os.ModeSymlink != 0 {
		i.issue("enlace_omitido", ctx)
		return nil
	}
	if !m.IsDir() {
		i.issue("directorio_invalido", ctx)
		return nil
	}
	rows, e := os.ReadDir(dir)
	if e != nil {
		i.issue("directorio_ilegible", ctx)
	}
	return rows
}
func openRegular(p string) (*os.File, error) {
	fd, e := syscall.Open(p, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return nil, e
	}
	f := os.NewFile(uintptr(fd), p)
	m, e := f.Stat()
	if e != nil || !m.Mode().IsRegular() {
		f.Close()
		return nil, errors.New("archivo_invalido")
	}
	return f, nil
}
func (i *Inventory) read(p string, ctx Issue, required bool) ([]byte, bool) {
	m, e := os.Lstat(p)
	if os.IsNotExist(e) {
		if required {
			i.issue("archivo_ausente", ctx)
		}
		return nil, false
	}
	if e != nil {
		i.issue("archivo_ilegible", ctx)
		return nil, false
	}
	if m.Mode()&os.ModeSymlink != 0 {
		i.issue("enlace_omitido", ctx)
		return nil, false
	}
	if !m.Mode().IsRegular() {
		i.issue("archivo_invalido", ctx)
		return nil, false
	}
	f, e := openRegular(p)
	if e != nil {
		i.issue("archivo_ilegible", ctx)
		return nil, false
	}
	defer f.Close()
	b, e := io.ReadAll(f)
	if e != nil {
		i.issue("archivo_ilegible", ctx)
		return nil, false
	}
	return b, true
}
func (i *Inventory) scanFiles(dir, rel string, ctx Issue, routes map[string]bool) int {
	n := 0
	for _, d := range i.entries(dir, ctx, false) {
		if rel == "info" && (d.Name() == "areas.json" || d.Name() == "name.txt") {
			continue
		}
		r := rel + "/" + d.Name()
		switch {
		case d.Type()&os.ModeSymlink != 0:
			i.issue("enlace_omitido", ctx)
		case d.IsDir():
			n += i.scanFiles(filepath.Join(dir, d.Name()), r, ctx, routes)
		case d.Type().IsRegular():
			routes[r] = true
			n++
		default:
			i.issue("archivo_no_regular", ctx)
		}
	}
	return n
}
func object(b []byte) map[string]any {
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	return m
}
func str(v any) string  { s, _ := v.(string); return s }
func array(v any) []any { a, _ := v.([]any); return a }
func (i *Inventory) add(c Counts) {
	i.Totals.Projects += c.Projects
	i.Totals.Areas += c.Areas
	i.Totals.Chats += c.Chats
	i.Totals.Logs += c.Logs
	i.Totals.Messages += c.Messages
	i.Totals.Summaries += c.Summaries
	i.Totals.Files += c.Files
}

var workDirs = []string{"ai", "files", "history", "tasks", "info"}

func Inventariar(root string) (Inventory, error) {
	i := Inventory{Version: 1, Projects: []Project{}, Issues: []Issue{}}
	if e := accessible(root); e != nil {
		return i, e
	}
	users := filepath.Join(root, "users")
	valid := false
	for _, d := range i.entries(users, Issue{Source: "usuarios"}, true) {
		if d.Name() == "default" {
			if d.IsDir() {
				valid = true
			} else if d.Type()&os.ModeSymlink != 0 {
				i.issue("enlace_omitido", Issue{Source: "cuenta"})
			} else {
				i.issue("directorio_invalido", Issue{Source: "cuenta"})
			}
			break
		}
	}
	if !valid {
		i.issue("cuenta_default_ausente", Issue{Source: "usuarios"})
		return i, nil
	}
	base := filepath.Join(users, "default", "projects")
	for _, d := range i.entries(base, Issue{Source: "proyectos"}, true) {
		if d.Type()&os.ModeSymlink != 0 {
			i.issue("enlace_omitido", Issue{Source: "proyectos"})
			continue
		}
		if !d.IsDir() {
			continue
		}
		n := len(i.Projects) + 1
		c := Counts{Projects: 1}
		ctx := Issue{Project: n}
		p := filepath.Join(base, d.Name())
		if !validID.MatchString(d.Name()) {
			i.issue("identificador_proyecto_invalido", ctx)
		}
		catalog := map[string]map[string]bool{}
		ctx.Source = "catalogo"
		found := false
		for _, d := range i.entries(filepath.Join(p, "info"), ctx, true) {
			if d.Name() == "areas.json" {
				found = true
			}
		}
		if !found {
			i.issue("catalogo_ausente", ctx)
		} else if b, ok := i.read(filepath.Join(p, "info", "areas.json"), ctx, true); ok {
			m := object(b)
			areas := array(m["areas"])
			if areas == nil {
				i.issue("catalogo_malformado", ctx)
			}
			for j, v := range areas {
				a, _ := v.(map[string]any)
				ac := ctx
				ac.Area = j + 1
				id := str(a["id"])
				if !validID.MatchString(id) {
					i.issue("area_invalida", ac)
					continue
				}
				if _, ok := catalog[id]; ok {
					i.issue("area_duplicada", ac)
					continue
				}
				c.Areas++
				catalog[id] = map[string]bool{}
				cs := array(a["chats"])
				if cs == nil {
					i.issue("chats_malformados", ac)
				}
				for k, v := range cs {
					cc := ac
					cc.Chat = k + 1
					m, _ := v.(map[string]any)
					id2 := str(m["id"])
					if !validID.MatchString(id2) {
						i.issue("chat_invalido", cc)
						continue
					}
					if catalog[id][id2] {
						i.issue("chat_duplicado", cc)
						continue
					}
					catalog[id][id2] = true
					c.Chats++
				}
			}
		}
		ctx.Source = "historial"
		chatDir := filepath.Join(p, "chat")
		routes := map[string]bool{}
		type ref struct {
			path string
			ctx  Issue
		}
		refs := []ref{}
		for _, d := range i.entries(chatDir, ctx, false) {
			if d.Name() == "history.jsonl" {
				if d.Type().IsRegular() {
					c.Files++
				} else if d.Type()&os.ModeSymlink != 0 {
					i.issue("enlace_omitido", Issue{Project: n, Source: "eventos"})
				}
			}
			if d.Name() != "areas" {
				continue
			}
			areaBase := filepath.Join(chatDir, d.Name())
			for j, a := range i.entries(areaBase, ctx, false) {
				ac := ctx
				ac.Directory = j + 1
				if !a.IsDir() {
					kind := "directorio_invalido"
					if a.Type()&os.ModeSymlink != 0 {
						kind = "enlace_omitido"
					}
					i.issue(kind, ac)
					continue
				}
				orphans := map[string]bool{}
				for k, f := range i.entries(filepath.Join(areaBase, a.Name()), ac, false) {
					fc := ac
					fc.File = k + 1
					summary := strings.HasSuffix(f.Name(), ".summary.json")
					log := strings.HasSuffix(f.Name(), ".jsonl")
					if !summary && !log {
						kind := "historial_no_reconocido"
						if f.Type()&os.ModeSymlink != 0 {
							kind = "enlace_omitido"
						}
						i.issue(kind, fc)
						continue
					}
					id := strings.TrimSuffix(f.Name(), ".jsonl")
					if summary {
						id = strings.TrimSuffix(f.Name(), ".summary.json")
					}
					if !catalog[a.Name()][id] && !orphans[id] {
						i.issue("chat_huerfano", fc)
						orphans[id] = true
					}
					b, ok := i.read(filepath.Join(areaBase, a.Name(), f.Name()), fc, false)
					if !ok {
						continue
					}
					if summary {
						if _, ok := object(b)["text"].(string); ok {
							c.Summaries++
						} else {
							i.issue("resumen_malformado", fc)
						}
						continue
					}
					c.Logs++
					for l, line := range strings.Split(string(b), "\n") {
						if strings.TrimSpace(line) == "" {
							continue
						}
						lc := fc
						lc.Line = l + 1
						m := object([]byte(line))
						role := str(m["role"])
						if role != "user" && role != "assistant" && role != "system" {
							i.issue("mensaje_malformado", lc)
							continue
						}
						c.Messages++
						if at, ok := m["attachments"]; ok {
							aa := array(at)
							if aa == nil {
								i.issue("adjuntos_malformados", lc)
								continue
							}
							for _, v := range aa {
								a, _ := v.(map[string]any)
								r := str(a["path"])
								if !strings.HasPrefix(r, "files/") {
									i.issue("adjunto_malformado", lc)
								} else {
									refs = append(refs, ref{r, lc})
								}
							}
						}
					}
				}
			}
		}
		for _, dir := range workDirs {
			c.Files += i.scanFiles(filepath.Join(p, dir), dir, Issue{Project: n, Source: dir}, routes)
		}
		for _, r := range refs {
			if !routes[r.path] {
				i.issue("adjunto_huerfano", r.ctx)
			}
		}
		for _, d := range i.entries(p, Issue{Project: n, Source: "proyecto"}, false) {
			if d.Name() == "rules.md" {
				if d.Type().IsRegular() {
					c.Files++
				} else if d.Type()&os.ModeSymlink != 0 {
					i.issue("enlace_omitido", Issue{Project: n, Source: "reglas"})
				}
			}
		}
		i.Projects = append(i.Projects, Project{n, c})
		i.add(c)
	}
	return i, nil
}
