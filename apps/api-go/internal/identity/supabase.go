package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Supabase struct {
	origin          string
	public, storage string
	client          *http.Client
}

// NewSupabase accepts only an HTTPS origin and a publishable key. No routes are mounted automatically.
func NewSupabase(origin, public, storage string, client *http.Client) (*Supabase, error) {
	u, e := url.Parse(origin)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || !regexp.MustCompile(`^sb_publishable_[A-Za-z0-9_-]+$`).MatchString(public) || storage == "" || strings.ContainsAny(storage, "\r\n") {
		return nil, errors.New("invalid identity configuration")
	}
	if client == nil {
		client = &http.Client{}
	}
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Supabase{strings.TrimSuffix(origin, "/"), public, storage, &c}, nil
}
func (s *Supabase) request(ctx context.Context, method, path, auth string, body any, timeout time.Duration) (*http.Response, error) {
	var payload io.Reader
	if body != nil {
		data, e := json.Marshal(body)
		if e != nil {
			return nil, e
		}
		payload = bytes.NewReader(data)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	req, e := http.NewRequestWithContext(ctx, method, s.origin+path, payload)
	if e != nil {
		cancel()
		return nil, e
	}
	req.Header.Set("apikey", s.public)
	req.Header.Set("Authorization", auth)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Content-Profile", "public")
	}
	resp, e := s.client.Do(req)
	if e != nil {
		cancel()
		return nil, e
	}
	resp.Body = &cancelBody{ReadCloser: resp.Body, cancel: cancel}
	return resp, nil
}

type cancelBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *cancelBody) Close() error { e := b.ReadCloser.Close(); b.cancel(); return e }

var uuidRE = regexp.MustCompile(`(?i)^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$`)

func (s *Supabase) Verify(ctx context.Context, token string) (bool, error) {
	r, e := s.request(ctx, "GET", "/auth/v1/user", "Bearer "+token, nil, 5*time.Second)
	if e != nil {
		return false, e
	}
	defer r.Body.Close()
	if r.StatusCode == 401 || r.StatusCode == 403 {
		return false, nil
	}
	if r.StatusCode < 200 || r.StatusCode >= 300 {
		return false, errors.New("identity unavailable")
	}
	var u struct {
		ID string `json:"id"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&u) != nil || !uuidRE.MatchString(u.ID) {
		return false, errors.New("invalid identity")
	}
	return true, nil
}
func (s *Supabase) RPC(ctx context.Context, name, auth string, p map[string]any) (any, int, error) {
	r, e := s.request(ctx, "POST", "/rest/v1/rpc/"+name, auth, p, 5*time.Second)
	if e != nil {
		return nil, 0, e
	}
	defer r.Body.Close()
	if r.StatusCode < 200 || r.StatusCode >= 300 {
		var x struct {
			Code string `json:"code"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&x)
		if name == "canjearInvitacion" {
			if r.StatusCode == 400 && x.Code == "P0001" {
				return nil, 400, nil
			}
			return nil, 0, errors.New("rpc unavailable")
		}
		if name == "misOrganizaciones" || name == "crearOrganizacion" {
			if r.StatusCode == 401 || r.StatusCode == 403 {
				return nil, 401, nil
			}
			if r.StatusCode == 400 && x.Code == "P0001" {
				return nil, 400, nil
			}
			return nil, 0, errors.New("rpc unavailable")
		}
		if r.StatusCode == 401 || (r.StatusCode == 403 && x.Code == "PGRST301") {
			return nil, 401, nil
		}
		if r.StatusCode == 403 || (name != "resolverArchivoV2" && r.StatusCode == 400 && x.Code == "P0001") {
			return nil, 404, nil
		}
		if name != "resolverArchivoV2" && r.StatusCode == 400 && x.Code == "22023" {
			return nil, 400, nil
		}
		return nil, 0, errors.New("rpc unavailable")
	}
	var v any
	d := json.NewDecoder(io.LimitReader(r.Body, 8<<20))
	d.UseNumber()
	if e = d.Decode(&v); e != nil {
		return nil, 0, e
	}
	return v, 0, nil
}
func (s *Supabase) Download(ctx context.Context, key string) (io.ReadCloser, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	req, e := http.NewRequestWithContext(ctx, "GET", s.origin+"/storage/v1/object/tasky-archivos-v2/"+key, nil)
	if e != nil {
		cancel()
		return nil, e
	}
	req.Header.Set("apikey", s.storage)
	req.Header.Set("Authorization", "Bearer "+s.storage)
	resp, e := s.client.Do(req)
	if e != nil {
		cancel()
		return nil, e
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body.Close()
		cancel()
		return nil, fmt.Errorf("storage unavailable")
	}
	return &cancelBody{ReadCloser: resp.Body, cancel: cancel}, nil
}
