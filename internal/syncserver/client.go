package syncserver

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
)

type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

func (c Client) Commit(space, device string, base map[string]string, files []File) (Version, []string, error) {
	b, _ := json.Marshal(commitRequest{Space: space, Device: device, Base: base, Files: files})
	h := c.HTTP
	if h == nil {
		h = http.DefaultClient
	}
	req, e := http.NewRequest("POST", c.BaseURL+"/v1/sync/commit", bytes.NewReader(b))
	if e != nil {
		return Version{}, nil, e
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Token != "" {
		req.Header.Set("X-API-Key", c.Token)
	}
	r, e := h.Do(req)
	if e != nil {
		return Version{}, nil, e
	}
	defer r.Body.Close()
	if r.StatusCode >= 300 {
		return Version{}, nil, fmt.Errorf("server returned %s", r.Status)
	}
	var out struct {
		OK        bool     `json:"ok"`
		Conflicts []string `json:"conflicts"`
		Version   Version  `json:"version"`
	}
	if e = json.NewDecoder(r.Body).Decode(&out); e != nil {
		return Version{}, nil, e
	}
	if !out.OK {
		return Version{}, out.Conflicts, nil
	}
	return out.Version, nil, nil
}
func (c Client) Download(space string) (Version, error) {
	h := c.HTTP
	if h == nil {
		h = http.DefaultClient
	}
	req, e := http.NewRequest("GET", c.BaseURL+"/v1/sync/download?space="+space, nil)
	if e != nil {
		return Version{}, e
	}
	if c.Token != "" {
		req.Header.Set("X-API-Key", c.Token)
	}
	r, e := h.Do(req)
	if e != nil {
		return Version{}, e
	}
	defer r.Body.Close()
	if r.StatusCode >= 300 {
		return Version{}, fmt.Errorf("server returned %s", r.Status)
	}
	var v Version
	if e = json.NewDecoder(r.Body).Decode(&v); e != nil {
		return v, e
	}
	if v.Space == "" {
		return v, fmt.Errorf("no version for space %s", space)
	}
	return v, nil
}
