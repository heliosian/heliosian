package googlephotos

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
)

const (
	Host         = "photospicker.googleapis.com"
	AccountsHost = "accounts.google.com"
	Scope        = "https://www.googleapis.com/auth/photospicker.mediaitems.readonly"
	discovery    = "https://" + AccountsHost + "/.well-known/openid-configuration"
	pictureMax   = 30 << 20
	PictureSize  = "=w2048-h2048"
)

type Client struct {
	ClientID string

	mu        sync.Mutex
	authorize string
}

type Polling struct {
	Interval string `json:"pollInterval"`
	Timeout  string `json:"timeoutIn"`
}

type Session struct {
	ID       string  `json:"id"`
	Picker   string  `json:"pickerUri"`
	Polling  Polling `json:"pollingConfig"`
	Expires  string  `json:"expireTime"`
	ItemsSet bool    `json:"mediaItemsSet"`
}

type File struct {
	BaseURL  string `json:"baseUrl"`
	MimeType string `json:"mimeType"`
	Filename string `json:"filename"`
}

type Item struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	File File   `json:"mediaFile"`
}

func (c *Client) authorizeEndpoint(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.authorize != "" {
		return c.authorize, nil
	}
	var doc struct {
		Authorize string `json:"authorization_endpoint"`
	}
	if err := call(ctx, http.MethodGet, discovery, "", nil, &doc); err != nil {
		return "", err
	}
	if doc.Authorize == "" {
		return "", fmt.Errorf("google's discovery document names no authorization endpoint")
	}
	c.authorize = doc.Authorize
	return c.authorize, nil
}

func (c *Client) SignInURL(ctx context.Context, redirect, state string) (string, error) {
	endpoint, err := c.authorizeEndpoint(ctx)
	if err != nil {
		return "", err
	}
	q := url.Values{
		"client_id":              {c.ClientID},
		"redirect_uri":           {redirect},
		"response_type":          {"token"},
		"scope":                  {Scope},
		"state":                  {state},
		"include_granted_scopes": {"true"},
	}
	return endpoint + "?" + q.Encode(), nil
}

func call(ctx context.Context, method, address, token string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, address, reader)
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("google photos %s %s: %s: %s", method, address, res.Status, raw)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func api(path string) string {
	return "https://" + Host + path
}

func CreateSession(ctx context.Context, token string, most int) (Session, error) {
	var s Session
	body := map[string]any{"pickingConfig": map[string]string{"maxItemCount": strconv.Itoa(most)}}
	err := call(ctx, http.MethodPost, api("/v1/sessions"), token, body, &s)
	return s, err
}

func GetSession(ctx context.Context, token, id string) (Session, error) {
	var s Session
	err := call(ctx, http.MethodGet, api("/v1/sessions/"+url.PathEscape(id)), token, nil, &s)
	return s, err
}

func DeleteSession(ctx context.Context, token, id string) error {
	return call(ctx, http.MethodDelete, api("/v1/sessions/"+url.PathEscape(id)), token, nil, nil)
}

func Picked(ctx context.Context, token, session string) ([]Item, error) {
	items := []Item{}
	page := ""
	for {
		q := url.Values{"sessionId": {session}, "pageSize": {"100"}}
		if page != "" {
			q.Set("pageToken", page)
		}
		var res struct {
			Items []Item `json:"mediaItems"`
			Next  string `json:"nextPageToken"`
		}
		if err := call(ctx, http.MethodGet, api("/v1/mediaItems?"+q.Encode()), token, nil, &res); err != nil {
			return nil, err
		}
		items = append(items, res.Items...)
		if res.Next == "" {
			return items, nil
		}
		page = res.Next
	}
}

func Download(ctx context.Context, token string, item Item) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, item.File.BaseURL+PictureSize, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("google photos download %s: %s", item.ID, res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, pictureMax))
}
