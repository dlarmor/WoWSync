package syncserver

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
)

type Client struct {
	BaseURL string
	HTTP    *http.Client
}

func (c Client) Commit(space, device string, base map[string]string, files []File) (Version, []string, error) {
	b, _ := json.Marshal(commitRequest{Space: space, Device: device, Base: base, Files: files})
	h := c.HTTP
	if h == nil {
		h = http.DefaultClient
	}
	r, e := h.Post(c.BaseURL+"/v1/sync/commit", "application/json", bytes.NewReader(b))
	if e != nil {
		return Version{}, nil, e
	}
	defer r.Body.Close()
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
	r, e := h.Get(c.BaseURL + "/v1/sync/download?space=" + space)
	if e != nil {
		return Version{}, e
	}
	defer r.Body.Close()
	var v Version
	if e = json.NewDecoder(r.Body).Decode(&v); e != nil {
		return v, e
	}
	if v.Space == "" {
		return v, fmt.Errorf("no version for space %s", space)
	}
	return v, nil
}
