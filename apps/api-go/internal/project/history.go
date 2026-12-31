package project

import (
	"encoding/json"
	ctx "github.com/Aanuar2323/tasky/apps/api-go/internal/context"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/storage"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func (h *Handler) history(w http.ResponseWriter, r *http.Request, op, root string, c *storage.Catalog, sync func() bool) {
	area := r.URL.Query().Get("areaId")
	switch op {
	case "preview":
		rel := r.URL.Query().Get("path")
		if !ctx.IsPreviewablePath(rel) {
			errOut(w, 403, "Vista previa no disponible para esta ruta")
			return
		}
		p, e := safe(root, rel)
		if e != nil {
			fail(w, e)
			return
		}
		b, e := os.ReadFile(p)
		if e != nil {
			fail(w, e)
			return
		}
		jsonOut(w, 200, ctx.BuildPreviewFromBuffer(b, filepath.Base(p)))
	case "add-to-history":
		var b struct {
			FilePath, AreaID, Filename string
			Summary                    *string
		}
		if !readBody(w, r, &b) {
			return
		}
		if !storage.ValidID(b.AreaID) || b.FilePath == "" || len([]rune(b.Filename)) > 120 || b.Summary != nil && len([]rune(*b.Summary)) > 500 {
			errOut(w, 400, "Datos inválidos")
			return
		}
		if !hasArea(c, b.AreaID) || !accessiblePath(root, c, b.FilePath) {
			errOut(w, 404, "area not found")
			return
		}
		src, e := safe(root, b.FilePath)
		if e != nil {
			fail(w, e)
			return
		}
		raw, e := os.ReadFile(src)
		if e != nil {
			fail(w, e)
			return
		}
		rel := "history/areas/" + b.AreaID + "/files"
		dir, e := safe(root, rel)
		if e != nil {
			fail(w, e)
			return
		}
		name := b.Filename
		if name == "" {
			name = path.Base(b.FilePath)
		}
		name, e = unique(dir, storage.SanitizeName(name, "archivo"), raw)
		if e != nil {
			fail(w, e)
			return
		}
		dest := path.Join(rel, name)
		if b.Summary != nil && *b.Summary != "" {
			meta, _ := json.Marshal(map[string]any{"summary": *b.Summary, "type": strings.ToLower(strings.TrimPrefix(filepath.Ext(name), ".")), "generatedAt": time.Now().UTC().Format(time.RFC3339Nano), "source": b.FilePath})
			if e = write(root, dest+".meta.json", meta); e != nil {
				fail(w, e)
				return
			}
		}
		if e = appendLog(root, map[string]any{"ts": time.Now().UnixMilli(), "action": "add_to_history", "from": b.FilePath, "to": dest, "areaId": b.AreaID, "filename": name, "summary": b.Summary}); e != nil {
			fail(w, e)
			return
		}
		if sync() {
			jsonOut(w, 200, map[string]any{"ok": true, "historyPath": dest})
		}
	case "generated-history":
		if !storage.ValidID(area) {
			errOut(w, 400, "areaId required")
			return
		}
		rel := "history/areas/" + area + "/files"
		dir, e := safe(root, rel)
		if e != nil {
			fail(w, e)
			return
		}
		entries, e := os.ReadDir(dir)
		if e != nil {
			jsonOut(w, 200, []any{})
			return
		}
		type group struct {
			Date  string           `json:"date"`
			Days  int              `json:"days"`
			Items []map[string]any `json:"items"`
		}
		groups := map[string]*group{}
		now := time.Now()
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		for _, f := range entries {
			if f.IsDir() || strings.HasSuffix(f.Name(), ".meta.json") {
				continue
			}
			info, e := f.Info()
			if e != nil {
				continue
			}
			mt := info.ModTime()
			day := time.Date(mt.Year(), mt.Month(), mt.Day(), 0, 0, 0, 0, mt.Location())
			days := int(today.Sub(day).Hours() / 24)
			key := day.Format("2006-01-02")
			g := groups[key]
			if g == nil {
				date := mt.Format("02/01")
				if days == 0 {
					date = "Hoy"
				} else if days == 1 {
					date = "Ayer"
				}
				g = &group{Date: date, Days: days, Items: []map[string]any{}}
				groups[key] = g
			}
			ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(f.Name()), "."))
			if ext == "" {
				ext = "FILE"
			}
			item := map[string]any{"title": f.Name(), "time": mt.Format("15:04"), "meta": ext, "path": path.Join(rel, f.Name())}
			meta, e := os.ReadFile(filepath.Join(dir, f.Name()+".meta.json"))
			if e == nil {
				var m map[string]any
				if json.Unmarshal(meta, &m) == nil && m["summary"] != nil && m["summary"] != "" {
					item["summary"] = m["summary"]
				}
			}
			g.Items = append(g.Items, item)
		}
		out := []*group{}
		for _, g := range groups {
			out = append(out, g)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Days < out[j].Days })
		jsonOut(w, 200, out)
	case "generated":
		if !storage.ValidID(area) {
			errOut(w, 400, "areaId inválido")
			return
		}
		found := map[string]map[string]any{}
		dir := filepath.Join(root, "files/generated/.tasky")
		entries, _ := os.ReadDir(dir)
		for _, f := range entries {
			if !strings.HasSuffix(f.Name(), ".json") || f.IsDir() {
				continue
			}
			b, e := os.ReadFile(filepath.Join(dir, f.Name()))
			if e != nil {
				continue
			}
			var s map[string]any
			if json.Unmarshal(b, &s) != nil || s["areaId"] != area {
				continue
			}
			name, _ := s["filename"].(string)
			chatID, _ := s["chatId"].(string)
			if name == "" || path.Base(name) != name || (chatID != "" && !hasChat(c, area, chatID)) {
				continue
			}
			rel := path.Join("files/generated", name)
			p, e := safe(root, rel)
			if e != nil {
				continue
			}
			if _, e = os.Stat(p); e != nil {
				continue
			}
			found[rel] = map[string]any{"path": rel, "filename": name, "type": s["type"], "summary": s["summary"], "createdAt": s["createdAt"], "chatId": s["chatId"]}
		}
		raw, e := h.Remote.Chat(r.Context(), "list", root, area, nil, nil)
		if e != nil {
			fail(w, e)
			return
		}
		var logs []struct {
			ChatID  string `json:"chatId"`
			Entries []struct {
				TS    int64            `json:"ts"`
				Files []map[string]any `json:"files"`
				File  map[string]any   `json:"file"`
			}
		}
		if json.Unmarshal(raw, &logs) != nil {
			fail(w, storage.ErrStorageUnavailable)
			return
		}
		for _, l := range logs {
			if !hasChat(c, area, l.ChatID) {
				continue
			}
			for _, entry := range l.Entries {
				files := entry.Files
				if len(files) == 0 && entry.File != nil {
					files = []map[string]any{entry.File}
				}
				for _, f := range files {
					rel, _ := f["url"].(string)
					if rel == "" {
						rel, _ = f["path"].(string)
					}
					if !strings.HasPrefix(rel, "files/") || found[rel] != nil {
						continue
					}
					p, e := safe(root, rel)
					if e != nil {
						continue
					}
					if _, e = os.Stat(p); e != nil {
						continue
					}
					name, _ := f["name"].(string)
					if name == "" {
						name, _ = f["filename"].(string)
					}
					if name == "" {
						name = path.Base(rel)
					}
					typ := f["type"]
					if typ == nil {
						typ = strings.TrimPrefix(path.Ext(name), ".")
					}
					var created any
					if entry.TS != 0 {
						created = time.UnixMilli(entry.TS).UTC().Format(time.RFC3339Nano)
					}
					found[rel] = map[string]any{"path": rel, "filename": name, "type": typ, "summary": f["summary"], "createdAt": created, "chatId": l.ChatID}
				}
			}
		}
		out := []map[string]any{}
		for _, f := range found {
			out = append(out, f)
		}
		sort.Slice(out, func(i, j int) bool {
			a, _ := out[i]["createdAt"].(string)
			b, _ := out[j]["createdAt"].(string)
			return a > b
		})
		if len(out) > 100 {
			out = out[:100]
		}
		jsonOut(w, 200, map[string]any{"files": out})
	}
}
