package vidigami

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	Site      = "https://app.vidigami.com/"
	APIHost   = "api.vidigami.com"
	MediaHost = "media.vidigami.com"

	answerMax  = 16 << 20
	pictureMax = 8 << 20

	listGap    = 250 * time.Millisecond
	askedGap   = 200 * time.Millisecond
	pictureGap = 25 * time.Millisecond
	answerWait = 30 * time.Second
)

var (
	ErrMissing      = errors.New("vidigami has no such album or photo")
	ErrTokenRefused = errors.New("vidigami does not accept the token")
	errNoToken      = errors.New("no vidigami token has been received")
	errNotMade      = errors.New("vidigami is still making the picture")
)

type School struct {
	SpaceID          string `json:"spaceId"`
	OrganizationID   string `json:"organizationId"`
	OrganizationSlug string `json:"organizationSlug"`

	Categories map[string]string `json:"categories"`
	Private    []string          `json:"private"`
}

func ParseSchool(text string) (School, error) {
	var school School
	if err := json.Unmarshal([]byte(text), &school); err != nil {
		return School{}, fmt.Errorf("the vidigami school: %w", err)
	}
	if school.SpaceID == "" || school.OrganizationID == "" || school.OrganizationSlug == "" || len(school.Categories) == 0 {
		return School{}, errors.New("the vidigami school lacks an id or its categories")
	}
	return school, nil
}

type Client struct {
	school School
	secret *Secret

	lists, asked, pictures pacer

	keeping sync.Mutex

	mu     sync.Mutex
	token  Token
	albums []album
	posts  []post
	photos map[string]*photoList
	taken  map[string]string
}

func New(school School, secret *Secret) *Client {
	return &Client{
		school:   school,
		secret:   secret,
		lists:    pacer{gap: listGap},
		asked:    pacer{gap: askedGap},
		pictures: pacer{gap: pictureGap},
		photos:   map[string]*photoList{},
		taken:    map[string]string{},
	}
}

type pacer struct {
	gap  time.Duration
	mu   sync.Mutex
	next time.Time
}

func (p *pacer) wait(ctx context.Context) error {
	p.mu.Lock()
	now := time.Now()
	if p.next.Before(now) {
		p.next = now
	}
	delay := p.next.Sub(now)
	p.next = p.next.Add(p.gap)
	p.mu.Unlock()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(delay):
		return nil
	}
}

// The token must not follow a redirect to another host.
var client = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (c *Client) query(ctx context.Context, pace *pacer, token Token, name, text string, variables map[string]any, result any) error {
	body, err := json.Marshal([]any{map[string]any{"operationName": name, "variables": variables, "query": text}})
	if err != nil {
		return err
	}
	if err := pace.wait(ctx); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, answerWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+APIHost+cmp.Or(token.path, defaultPath)+"?"+name, bytes.NewReader(body))
	if err != nil {
		return err
	}
	for key, value := range map[string]string{
		"Content-Type":     "application/json",
		"Organization-Id":  c.school.OrganizationID,
		"x-org-identifier": c.school.OrganizationSlug,
		"Space-Id":         c.school.SpaceID,
		"x-space-id":       c.school.SpaceID,
	} {
		req.Header.Set(key, value)
	}
	res, err := send(req, token)
	if err != nil {
		return fmt.Errorf("vidigami %s: %w", name, err)
	}
	defer res.Body.Close()
	data, err := readAll(res.Body, answerMax)
	if err != nil {
		return fmt.Errorf("vidigami %s: %w", name, err)
	}
	if res.StatusCode == http.StatusUnauthorized {
		return ErrTokenRefused
	}
	var replies []struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Extensions struct {
				Code string `json:"code"`
			} `json:"extensions"`
		} `json:"errors"`
	}
	if json.Unmarshal(data, &replies) != nil {
		replies = nil
		if json.Unmarshal(append(append([]byte("["), data...), ']'), &replies) != nil {
			return fmt.Errorf("vidigami %s: %s", name, res.Status)
		}
	}
	if len(replies) == 0 {
		return fmt.Errorf("vidigami %s: %s, an empty answer", name, res.Status)
	}
	if errs := replies[0].Errors; len(errs) > 0 {
		if errs[0].Extensions.Code == "UNAUTHENTICATED" {
			return ErrTokenRefused
		}
		// Its message could hold names.
		return fmt.Errorf("vidigami %s: %s, error %q", name, res.Status, errs[0].Extensions.Code)
	}
	if res.StatusCode != http.StatusOK || len(replies[0].Data) == 0 {
		return fmt.Errorf("vidigami %s: %s", name, res.Status)
	}
	if err := json.Unmarshal(replies[0].Data, result); err != nil {
		return fmt.Errorf("vidigami %s: the answer has an unexpected form", name)
	}
	return nil
}

func (c *Client) current() (Token, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token.value == "" {
		return Token{}, errNoToken
	}
	return c.token, nil
}

func (c *Client) media(ctx context.Context, address, part string) (*http.Response, error) {
	token, err := c.current()
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.Host != MediaHost || u.User != nil {
		return nil, errors.New("vidigami gave an unexpected picture address")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.New("vidigami gave an unexpected picture address")
	}
	if part != "" {
		req.Header.Set("Range", part)
	}
	return send(req, token)
}

func (c *Client) picture(ctx context.Context, address string) ([]byte, error) {
	if err := c.pictures.wait(ctx); err != nil {
		return nil, err
	}
	res, err := c.media(ctx, address, "")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusFound:
		return nil, errNotMade
	case res.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("vidigami picture: %s", res.Status)
	case !strings.HasPrefix(res.Header.Get("Content-Type"), "image/"):
		return nil, errors.New("vidigami picture: not an image")
	}
	return readAll(res.Body, pictureMax)
}

func send(req *http.Request, token Token) (*http.Response, error) {
	req.Header.Set("Authorization", "Bearer "+token.value)
	res, err := client.Do(req)
	// url.Error carries the whole address, which must stay out of the logs.
	if failed, ok := errors.AsType[*url.Error](err); ok {
		return nil, failed.Err
	}
	return res, err
}

func readAll(body io.Reader, most int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, most+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > most {
		return nil, fmt.Errorf("an answer of more than %d bytes", most)
	}
	return data, nil
}
