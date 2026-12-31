// Package storage implements the existing server-side Supabase contracts.
package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var idRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var shaRE = regexp.MustCompile(`^[a-f0-9]{64}$`)

func ValidID(id string) bool { return idRE.MatchString(id) }

var ErrCatalogUnavailable = errors.New("No se pudo acceder al catálogo de proyectos en Supabase.")
var ErrStorageUnavailable = errors.New("No se pudo acceder al historial en Supabase.")
var ErrInvalidPath = errors.New("Invalid path")

type Config struct {
	URL, Key       string
	Client         *http.Client
	OrganizationID int64
}
type Remote struct {
	origin, key    string
	client         *http.Client
	organizationID int64
}

func NewRemote(c Config) (*Remote, error) {
	u, e := url.Parse(c.URL)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || c.Key == "" || strings.HasPrefix(c.Key, "sb_publishable_") {
		return nil, errors.New("Configura TASKY_SUPABASE_URL y la clave privada del servidor.")
	}
	// The legacy RPCs and bucket paths are scoped to organization 1 in SQL.
	// Never use this adapter for V2 or allow misleading configurable scope.
	if c.OrganizationID != 1 {
		return nil, errors.New("El almacenamiento heredado solo admite la organización 1.")
	}
	client := c.Client
	if client == nil {
		client = &http.Client{}
	}
	copyClient := *client
	copyClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Remote{u.Scheme + "://" + u.Host, c.Key, &copyClient, c.OrganizationID}, nil
}
func (r *Remote) request(ctx context.Context, method, path string, body []byte, contentType string, timeout time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, method, r.origin+path, bytes.NewReader(body))
	if e != nil {
		return nil, e
	}
	req.Header.Set("apikey", r.key)
	if !strings.HasPrefix(r.key, "sb_secret_") {
		req.Header.Set("Authorization", "Bearer "+r.key)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if strings.HasPrefix(path, "/storage/") && method == http.MethodPost {
		req.Header.Set("x-upsert", "true")
	}
	res, e := r.client.Do(req)
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("supabase HTTP %d", res.StatusCode)
	}
	return io.ReadAll(res.Body)
}
func (r *Remote) rpc(ctx context.Context, name string, body any, out any) error {
	b, e := json.Marshal(body)
	if e != nil {
		return e
	}
	raw, e := r.request(ctx, "POST", "/rest/v1/rpc/"+name, b, "application/json", 10*time.Second)
	if e != nil {
		return ErrStorageUnavailable
	}
	if len(raw) == 0 {
		raw = []byte("null")
	}
	if !json.Valid(raw) {
		return ErrStorageUnavailable
	}
	if out != nil {
		if json.Unmarshal(raw, out) != nil {
			return ErrStorageUnavailable
		}
	}
	return nil
}
func (r *Remote) catalogRPC(ctx context.Context, name string, body, out any) error {
	e := r.rpc(ctx, name, body, out)
	if e != nil {
		return ErrCatalogUnavailable
	}
	return nil
}

type Project struct {
	ID string `json:"id"`
}
type Catalog struct {
	Areas        []json.RawMessage `json:"areas"`
	ActiveAreaID string            `json:"activeAreaId"`
	ProjectName  string            `json:"projectName,omitempty"`
}

func (r *Remote) ListProjects(ctx context.Context) ([]Project, error) {
	out := []Project{}
	after := ""
	seen := map[string]bool{}
	for {
		q := url.Values{"select": {"ID_proyecto"}, "ID_organizacion": {"eq." + fmt.Sprint(r.organizationID)}, "BL_estado": {"eq.true"}, "order": {"ID_proyecto.asc"}, "limit": {"200"}}
		if after != "" {
			q.Set("ID_proyecto", "gt."+after)
		}
		raw, e := r.request(ctx, "GET", "/rest/v1/proyectos?"+q.Encode(), nil, "", 10*time.Second)
		var rows []struct {
			ID string `json:"ID_proyecto"`
		}
		if e != nil || json.Unmarshal(raw, &rows) != nil || rows == nil {
			return nil, ErrCatalogUnavailable
		}
		if len(rows) == 0 {
			return out, nil
		}
		for _, row := range rows {
			if !ValidID(row.ID) || seen[row.ID] {
				return nil, ErrCatalogUnavailable
			}
			seen[row.ID] = true
			out = append(out, Project{row.ID})
			after = row.ID
		}
	}
}
func (r *Remote) readProject(ctx context.Context, id string) (*Catalog, error) {
	if !ValidID(id) {
		return nil, ErrInvalidPath
	}
	var raw json.RawMessage
	if e := r.catalogRPC(ctx, "leerCatalogoProyecto", map[string]any{"p_proyecto": id}, &raw); e != nil {
		return nil, e
	}
	if string(raw) == "null" {
		return nil, nil
	}
	var v struct {
		Areas  json.RawMessage `json:"areas"`
		Active *string         `json:"activeAreaId"`
		Name   *string         `json:"projectName"`
	}
	if json.Unmarshal(raw, &v) != nil || v.Active == nil || v.Name == nil || len(v.Areas) == 0 || v.Areas[0] != '[' {
		return nil, ErrCatalogUnavailable
	}
	var areas []json.RawMessage
	if json.Unmarshal(v.Areas, &areas) != nil {
		return nil, ErrCatalogUnavailable
	}
	return &Catalog{areas, *v.Active, *v.Name}, nil
}
func (r *Remote) writeProject(ctx context.Context, id string, name any, c Catalog) error {
	if !ValidID(id) {
		return ErrInvalidPath
	}
	if c.Areas == nil {
		return errors.New("Catálogo de áreas inválido.")
	}
	return r.catalogRPC(ctx, "guardarCatalogoProyecto", map[string]any{"p_proyecto": id, "p_nombre": name, "p_catalogo": map[string]any{"areas": c.Areas, "activeAreaId": c.ActiveAreaID}, "p_programa": "backendTasky"}, nil)
}
func (r *Remote) CreateProject(ctx context.Context, id, name string, c Catalog) (Project, error) {
	if name == "" {
		name = "Tasky"
	}
	e := r.writeProject(ctx, id, name, c)
	return Project{id}, e
}

// GetProjectCatalog returns the authoritative full catalog in one RPC.
func (r *Remote) GetProjectCatalog(ctx context.Context, id string) (*Catalog, error) {
	return r.readProject(ctx, id)
}
func (r *Remote) GetAreas(ctx context.Context, id string) (*Catalog, error) {
	v, e := r.readProject(ctx, id)
	if v != nil {
		v.ProjectName = ""
	}
	return v, e
}
func (r *Remote) SaveAreas(ctx context.Context, id string, c Catalog) error {
	return r.writeProject(ctx, id, nil, c)
}
func (r *Remote) GetProjectName(ctx context.Context, id string) (*string, error) {
	v, e := r.readProject(ctx, id)
	if v == nil {
		return nil, e
	}
	return &v.ProjectName, e
}
func (r *Remote) ProjectExists(ctx context.Context, id string) (bool, error) {
	if !ValidID(id) {
		return false, ErrInvalidPath
	}
	q := url.Values{"select": {"ID_proyecto"}, "ID_organizacion": {"eq." + fmt.Sprint(r.organizationID)}, "BL_estado": {"eq.true"}, "ID_proyecto": {"eq." + id}, "limit": {"1"}}
	raw, e := r.request(ctx, "GET", "/rest/v1/proyectos?"+q.Encode(), nil, "", 10*time.Second)
	var rows []struct {
		ID string `json:"ID_proyecto"`
	}
	if e != nil || json.Unmarshal(raw, &rows) != nil || rows == nil {
		return false, ErrCatalogUnavailable
	}
	for _, v := range rows {
		if v.ID != id {
			return false, ErrCatalogUnavailable
		}
	}
	return len(rows) > 0, nil
}
func chatIDs(root, area string, chat *string) (map[string]any, error) {
	project := filepath.Base(root)
	if !ValidID(project) || !ValidID(area) || (chat != nil && !ValidID(*chat)) {
		return nil, ErrInvalidPath
	}
	b := map[string]any{"p_project": project, "p_area": area}
	if chat != nil {
		b["p_chat"] = *chat
	}
	return b, nil
}
func (r *Remote) Chat(ctx context.Context, action, root, area string, chat *string, extra map[string]any) (json.RawMessage, error) {
	names := map[string]string{"read": "historialLeer", "append": "historialAnexar", "truncate": "historialTruncar", "summary": "historialGuardarResumen", "list": "historialListar", "remove": "historialEliminar", "import": "historialImportar"}
	name, ok := names[action]
	if !ok {
		return nil, errors.New("invalid chat operation")
	}
	if (action == "list" && chat != nil) || (action != "list" && action != "remove" && chat == nil) {
		return nil, ErrInvalidPath
	}
	b, e := chatIDs(root, area, chat)
	if e != nil {
		return nil, e
	}
	if action == "remove" && chat == nil {
		b["p_chat"] = nil
	}
	required := map[string][]string{"append": {"p_entry"}, "summary": {"p_summary"}, "import": {"p_entries", "p_summary"}}[action]
	if len(extra) != len(required) {
		return nil, errors.New("invalid chat argument")
	}
	for _, k := range required {
		v, ok := extra[k]
		if !ok {
			return nil, errors.New("invalid chat argument")
		}
		b[k] = v
	}
	var out json.RawMessage
	e = r.rpc(ctx, name, b, &out)
	return out, e
}

type WorkspaceManifest map[string]string
type WorkspaceRecord struct {
	ProjectID string            `json:"projectId"`
	Manifest  WorkspaceManifest `json:"manifest"`
}

func (r *Remote) ListWorkspaces(ctx context.Context) ([]WorkspaceRecord, error) {
	var out []WorkspaceRecord
	e := r.rpc(ctx, "tasky_chat_archivos_listar", map[string]any{}, &out)
	if e == nil && out == nil {
		return nil, ErrStorageUnavailable
	}
	return out, e
}
func (r *Remote) SaveWorkspace(ctx context.Context, id string, prior, current WorkspaceManifest, sizes map[string]int64) (string, error) {
	if !ValidID(id) {
		return "", ErrInvalidPath
	}
	if validateManifest(current) != nil || (prior != nil && validateManifest(prior) != nil) || len(sizes) != len(current) {
		return "", ErrInvalidPath
	}
	for rel := range current {
		size, exists := sizes[rel]
		if !exists || size < 0 {
			return "", ErrInvalidPath
		}
	}
	var out string
	e := r.rpc(ctx, "tasky_chat_archivos_guardar", map[string]any{"p_proyecto": id, "p_esperado": prior, "p_indice": current, "p_bytes": sizes}, &out)
	if e == nil && out != "saved" && out != "unchanged" && out != "conflict" {
		return "", ErrStorageUnavailable
	}
	return out, e
}
func (r *Remote) object(ctx context.Context, method, project, sha string, data []byte) ([]byte, error) {
	if !ValidID(project) || !shaRE.MatchString(sha) {
		return nil, ErrInvalidPath
	}
	prefix := "object"
	if method == "GET" {
		prefix = "object/authenticated"
	}
	ct := ""
	if method == "POST" {
		ct = "application/octet-stream"
	}
	return r.request(ctx, method, "/storage/v1/"+prefix+"/tasky-private-workspace/"+project+"/"+sha, data, ct, 60*time.Second)
}
func (r *Remote) Upload(ctx context.Context, project, sha string, data []byte) error {
	_, e := r.object(ctx, "POST", project, sha, data)
	return e
}
func (r *Remote) Download(ctx context.Context, project, sha string) ([]byte, error) {
	return r.object(ctx, "GET", project, sha, nil)
}
