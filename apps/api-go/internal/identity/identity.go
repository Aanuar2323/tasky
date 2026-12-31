// Package identity provides the explicitly opted-in V2 laboratory handlers.
package identity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

type Backend interface {
	Verify(context.Context, string) (bool, error)
	RPC(context.Context, string, string, map[string]any) (any, int, error)
	Download(context.Context, string) (io.ReadCloser, error)
}

var idRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var bearerRE = regexp.MustCompile(`(?i)^Bearer ([A-Za-z0-9._~+/-]+=*)$`)
var tokenRE = regexp.MustCompile(`^[a-f0-9]{64}$`)

type handler struct{ b Backend }

func NewHandler(b Backend) http.Handler { return &handler{b} }
func fail(w http.ResponseWriter, n int) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(n)
	_, _ = io.WriteString(w, http.StatusText(n))
}
func jsonOut(w http.ResponseWriter, n int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(n)
	_ = json.NewEncoder(w).Encode(v)
}
func orgID(s string) (int, bool) {
	if len(s) == 0 || s[0] < '1' || s[0] > '9' {
		return 0, false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, e := strconv.ParseInt(s, 10, 32)
	return int(n), e == nil && n > 0
}
func rows(v any) ([]any, bool)         { a, ok := v.([]any); return a, ok }
func obj(v any) (map[string]any, bool) { a, ok := v.(map[string]any); return a, ok }
func project(v any, fields ...string) map[string]any {
	r := map[string]any{}
	m, _ := obj(v)
	for _, f := range fields {
		if x, ok := m[f]; ok {
			r[f] = x
		}
	}
	return r
}
func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if strings.Trim(r.URL.Path, "/") == "laboratorio/organizaciones" {
		w.Header().Set("Cache-Control", "no-store")
	}
	if strings.Trim(r.URL.Path, "/") == "laboratorio/invitaciones/canjear" && r.Method != "POST" {
		fail(w, 404)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/laboratorio/espacio/descarga/") {
		w.Header().Set("X-Content-Type-Options", "nosniff")
	}
	match := bearerRE.FindStringSubmatch(r.Header.Get("Authorization"))
	if len(match) == 0 {
		fail(w, 401)
		return
	}
	ok, e := h.b.Verify(r.Context(), match[1])
	if e != nil {
		fail(w, 503)
		return
	}
	if !ok {
		fail(w, 401)
		return
	}
	auth := r.Header.Get("Authorization")
	call := func(name string, p map[string]any) (any, bool) {
		v, s, e := h.b.RPC(r.Context(), name, auth, p)
		if e != nil {
			fail(w, 503)
			return nil, false
		}
		if s != 0 {
			fail(w, s)
			return nil, false
		}
		return v, true
	}
	path := strings.Trim(r.URL.Path, "/")
	parts := strings.Split(strings.Trim(r.URL.EscapedPath(), "/"), "/")
	for i := range parts {
		decoded, err := url.PathUnescape(parts[i])
		if err != nil {
			fail(w, 400)
			return
		}
		parts[i] = decoded
	}
	if path == "laboratorio/organizaciones" {
		if r.Method == "GET" {
			v, ok := call("misOrganizaciones", map[string]any{})
			if !ok {
				return
			}
			a, ok := rows(v)
			if !ok {
				fail(w, 503)
				return
			}
			out := make([]any, 0, len(a))
			for _, x := range a {
				m, yes := obj(x)
				n, nok := integer(m["ID_organizacion"])
				_, sok := m["DS_nombre"].(string)
				if !yes || !nok || n < 1 || !sok {
					fail(w, 503)
					return
				}
				out = append(out, project(m, "ID_organizacion", "DS_nombre"))
			}
			jsonOut(w, 200, out)
			return
		}
		if r.Method == "POST" {
			body, ok := readBody(w, r)
			if !ok {
				return
			}
			name, ok := body["nombre"].(string)
			if !ok || strings.TrimSpace(name) == "" || len(utf16.Encode([]rune(name))) > 200 {
				fail(w, 400)
				return
			}
			v, ok := call("crearOrganizacion", map[string]any{"nombre": strings.TrimSpace(name)})
			if !ok {
				return
			}
			n, ok := integer(v)
			if !ok || n < 1 {
				fail(w, 503)
				return
			}
			jsonOut(w, 201, map[string]any{"ID_organizacion": n})
			return
		}
		fail(w, 404)
		return
	}
	if path == "laboratorio/invitaciones/canjear" && r.Method == "POST" {
		body, ok := readBody(w, r)
		if !ok {
			return
		}
		token, _ := body["token"].(string)
		if !tokenRE.MatchString(token) {
			fail(w, 400)
			return
		}
		hash := sha256.Sum256([]byte(token))
		v, status, e := h.b.RPC(r.Context(), "canjearInvitacion", auth, map[string]any{"prueba": hex.EncodeToString(hash[:])})
		if status == 400 {
			jsonOut(w, 400, map[string]any{"error": "Invitación no disponible"})
			return
		}
		if e != nil || status != 0 {
			fail(w, 503)
			return
		}
		n, ok := integer(v)
		if !ok || n < 1 {
			fail(w, 503)
			return
		}
		jsonOut(w, 200, map[string]any{"organizacion": n})
		return
	}
	if len(parts) < 4 || parts[0] != "laboratorio" || parts[1] != "espacio" {
		fail(w, 404)
		return
	}
	if parts[2] == "descarga" {
		if r.Method != "GET" || len(parts) != 6 {
			fail(w, 404)
			return
		}
		org, ok := orgID(parts[3])
		if !ok || !idRE.MatchString(parts[4]) || !idRE.MatchString(parts[5]) {
			fail(w, 400)
			return
		}
		v, ok := call("resolverArchivoV2", map[string]any{"org": org, "proyecto": parts[4], "archivo": parts[5]})
		if !ok {
			return
		}
		a, ok := rows(v)
		if !ok || len(a) > 1 {
			fail(w, 503)
			return
		}
		if len(a) == 0 {
			fail(w, 404)
			return
		}
		m, ok := obj(a[0])
		if !ok || m["ID_archivo"] != parts[5] {
			fail(w, 503)
			return
		}
		stream, e := h.b.Download(r.Context(), fmt.Sprintf("organizaciones/%s/proyectos/%s/archivos/%s", parts[3], parts[4], parts[5]))
		if e != nil {
			fail(w, 503)
			return
		}
		defer stream.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="archivo"`)
		n, copyErr := io.Copy(w, stream)
		if copyErr != nil {
			if n == 0 {
				fail(w, 503)
				return
			}
			panic(http.ErrAbortHandler)
		}
		return
	}
	org, ok := orgID(parts[2])
	if !ok {
		fail(w, 400)
		return
	}
	p := map[string]any{"org": org}
	name, kind := "", ""
	if len(parts) == 4 && parts[3] == "catalogo" && r.Method == "GET" {
		name, kind = "catalogoCompartido", "catalogo"
	} else if len(parts) == 4 && parts[3] == "proyectos" && r.Method == "POST" {
		name, kind = "crearProyectoV2", "nombre"
	} else if len(parts) >= 6 && parts[3] == "proyectos" && parts[5] == "areas" {
		if !idRE.MatchString(parts[4]) {
			fail(w, 400)
			return
		}
		p["proyecto"] = parts[4]
		if len(parts) == 6 && r.Method == "POST" {
			name, kind = "crearAreaV2", "nombre"
		} else if len(parts) >= 8 {
			if !idRE.MatchString(parts[6]) {
				fail(w, 400)
				return
			}
			p["area"] = parts[6]
			switch {
			case len(parts) == 8 && parts[7] == "chats" && r.Method == "GET":
				name, kind = "listarChatsV2", "chats"
			case len(parts) == 8 && parts[7] == "reglas" && r.Method == "GET":
				name, kind = "listarreglasArea", "reglas"
			case len(parts) == 8 && parts[7] == "contexto" && r.Method == "GET":
				name, kind = "listarcontextoArea", "contexto"
			case len(parts) >= 9 && parts[7] == "chats":
				if !idRE.MatchString(parts[8]) {
					fail(w, 400)
					return
				}
				p["chat"] = parts[8]
				if len(parts) == 9 && r.Method == "GET" {
					name, kind = "leerChatV2", "chat"
				} else if len(parts) == 10 && parts[9] == "mensajes" {
					if r.Method == "GET" {
						name, kind = "mensajesChatV2", "mensajes"
					} else if r.Method == "POST" {
						name, kind = "anexarMensajeUsuarioV2", "contenido"
					}
				}
			}
		}
	}
	if name == "" {
		fail(w, 404)
		return
	}
	if kind == "chats" || kind == "mensajes" {
		q := r.URL.Query()
		if len(q["limite"]) > 1 || len(q["despues"]) > 1 {
			fail(w, 400)
			return
		}
		limit := "50"
		if vals, exists := q["limite"]; exists {
			limit = vals[0]
		}
		n, err := strconv.Atoi(limit)
		if err != nil || n < 1 || n > 100 || strconv.Itoa(n) != limit {
			fail(w, 400)
			return
		}
		after := ""
		afterPresent := false
		if vals, exists := q["despues"]; exists {
			after = vals[0]
			afterPresent = true
		}
		if kind == "mensajes" {
			if !afterPresent {
				after = "-1"
			}
			if !regexp.MustCompile(`^(?:-1|0|[1-9][0-9]{0,14})$`).MatchString(after) {
				fail(w, 400)
				return
			}
			i, _ := strconv.ParseInt(after, 10, 64)
			p["despues"] = i
		} else {
			if after != "" && !idRE.MatchString(after) {
				fail(w, 400)
				return
			}
			p["despues"] = after
		}
		p["limite"] = n
	}
	if kind == "nombre" || kind == "contenido" {
		body, ok := readBody(w, r)
		if !ok {
			return
		}
		v, ok := body[kind].(string)
		if !ok || strings.TrimSpace(v) == "" || (kind == "nombre" && utf8.RuneCountInString(strings.TrimSpace(v)) > 120) || (kind == "contenido" && len(v) > 65536) {
			fail(w, 400)
			return
		}
		if kind == "nombre" {
			v = strings.TrimSpace(v)
		}
		p[kind] = v
	}
	v, ok := call(name, p)
	if !ok {
		return
	}
	if kind == "nombre" {
		id, ok := v.(string)
		if !ok || !idRE.MatchString(id) {
			fail(w, 503)
			return
		}
		jsonOut(w, 201, map[string]any{"id": id})
		return
	}
	a, ok := rows(v)
	if !ok {
		fail(w, 503)
		return
	}
	if kind == "contenido" {
		if len(a) != 1 {
			fail(w, 503)
			return
		}
		m, ok := obj(a[0])
		id, _ := m["ID_mensaje"].(string)
		n, nok := integer(m["NU_orden"])
		if !ok || !idRE.MatchString(id) || !nok || n < 0 {
			fail(w, 503)
			return
		}
		jsonOut(w, 201, project(m, "ID_mensaje", "NU_orden"))
		return
	}
	if kind == "chat" && len(a) != 1 {
		fail(w, 404)
		return
	}
	out := make([]any, 0, len(a))
	for _, x := range a {
		switch kind {
		case "catalogo":
			m, _ := obj(x)
			areas := []any{}
			if ar, ok := rows(m["areas"]); ok {
				for _, z := range ar {
					areas = append(areas, project(z, "id", "nombre", "orden"))
				}
			}
			out = append(out, map[string]any{"id": m["id"], "nombre": m["nombre"], "areas": areas})
		case "chats", "chat":
			out = append(out, project(x, "ID_chat", "DS_nombre"))
		case "mensajes":
			out = append(out, project(x, "ID_mensaje", "NU_orden", "CD_rol", "DS_contenido"))
		case "reglas":
			out = append(out, project(x, "ID_regla", "DS_nombre", "DS_contenido", "NU_orden"))
		case "contexto":
			out = append(out, project(x, "ID_contexto", "DS_nombre", "DS_contenido", "NU_orden"))
		}
	}
	if kind == "chat" {
		jsonOut(w, 200, out[0])
	} else {
		jsonOut(w, 200, out)
	}
}
func integer(v any) (int64, bool) {
	switch n := v.(type) {
	case float64:
		if n < 0 || n > 9007199254740991 || float64(int64(n)) != n {
			return 0, false
		}
		return int64(n), true
	case int:
		return int64(n), true
	case int64:
		return n, true
	case json.Number:
		f, e := n.Float64()
		if e != nil || f < 0 || f > 9007199254740991 || float64(int64(f)) != f {
			return 0, false
		}
		return int64(f), true
	}
	return 0, false
}
func readBody(w http.ResponseWriter, r *http.Request) (map[string]any, bool) {
	defer r.Body.Close()
	b, e := io.ReadAll(io.LimitReader(r.Body, 70*1024+1))
	if e != nil {
		fail(w, 400)
		return nil, false
	}
	if len(b) > 70*1024 {
		fail(w, 413)
		return nil, false
	}
	var m map[string]any
	if e = json.Unmarshal(b, &m); e != nil {
		fail(w, 400)
		return nil, false
	}
	return m, true
}
