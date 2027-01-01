package vidigami

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	photosPerRequest = 500
	maxPhotoRequests = 20
	photosFresh      = 10 * time.Minute
	photosWait       = time.Minute
	pictureTries     = 6
	pictureWait      = 300 * time.Millisecond

	largestPicture = 4096
)

var (
	pictureSides = map[string]int{"small": 512, "medium": 1280, "large": 2048}
	pictureSize  = regexp.MustCompile(`/dyn/max_D/\d+-\d+`)
)

type Photo struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Taken   string `json:"taken,omitempty"`
	Seconds int    `json:"seconds,omitempty"`
}

type item struct {
	Photo
	video             bool
	at                time.Time
	picture, original string
}

const photoFields = `nodes {
        id
        type
        status
        width
        height
        duration
        capturedAt
        picture: url(format: IMAGE_L)
        original: downloadUrl(format: ORIGINAL)
      }
      pageInfo { endCursor hasNextPage }`

const pagePhotosQuery = `query GetPageMedia($id: ID!, $first: Int, $after: String) {
  owner: page(id: $id) {
    id
    mediaConnection(first: $first, after: $after, includeCollections: true) {
      ` + photoFields + `
    }
  }
}`

const albumPhotosQuery = `query GetEventMedia($id: ID!, $first: Int, $after: String) {
  owner: event(id: $id) {
    id
    mediaConnection(first: $first, after: $after) {
      ` + photoFields + `
    }
  }
}`

type photoNode struct {
	ID         string  `json:"id"`
	Type       string  `json:"type"`
	Status     string  `json:"status"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	Duration   float64 `json:"duration"`
	CapturedAt string  `json:"capturedAt"`
	Picture    string  `json:"picture"`
	Original   string  `json:"original"`
}

func available(nodes []photoNode) []item {
	photos := []item{}
	for _, n := range nodes {
		if n.Status != "AVAILABLE" || n.ID == "" || n.Width <= 0 || n.Height <= 0 {
			continue
		}
		p := item{Photo: Photo{ID: n.ID, Kind: "photo", Width: n.Width, Height: n.Height}, at: parseTime(n.CapturedAt), picture: n.Picture, original: n.Original}
		if !p.at.IsZero() {
			p.Taken = p.at.Format(time.DateOnly)
		}
		if n.Type == "VIDEO" {
			p.video, p.Kind, p.Seconds = true, "video", int(n.Duration/1000+0.5)
		}
		photos = append(photos, p)
	}
	return photos
}

func shownPhotos(items []item) []Photo {
	photos := []Photo{}
	for _, p := range items {
		photos = append(photos, p.Photo)
	}
	return photos
}

type photoList struct {
	done   chan struct{}
	photos []item
	err    error
	read   time.Time
}

func (c *Client) listed(id string) (album, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	i := slices.IndexFunc(c.albums, func(a album) bool { return a.ID == id })
	if i < 0 {
		return album{}, ErrMissing
	}
	return c.albums[i], nil
}

func (c *Client) items(ctx context.Context, id string) ([]item, error) {
	a, err := c.listed(id)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	list := c.photos[id]
	if list == nil || !list.read.IsZero() && time.Since(list.read) > photosFresh {
		list = &photoList{done: make(chan struct{})}
		c.photos[id] = list
		go c.readPhotos(list, a)
	}
	c.mu.Unlock()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-list.done:
		return list.photos, list.err
	}
}

func (c *Client) readPhotos(list *photoList, a album) {
	ctx, cancel := context.WithTimeout(context.Background(), photosWait)
	defer cancel()
	name, text := "GetEventMedia", albumPhotosQuery
	if a.page {
		name, text = "GetPageMedia", pagePhotosQuery
	}
	photos := []item{}
	token, err := c.current()
	if err == nil {
		err = follow(maxPhotoRequests, func(after any) (pageInfo, error) {
			var data struct {
				Owner struct {
					MediaConnection struct {
						Nodes    []photoNode `json:"nodes"`
						PageInfo pageInfo    `json:"pageInfo"`
					} `json:"mediaConnection"`
				} `json:"owner"`
			}
			err := c.query(ctx, &c.asked, token, name, text, map[string]any{"id": a.ID, "first": photosPerRequest, "after": after}, &data)
			photos = append(photos, available(data.Owner.MediaConnection.Nodes)...)
			return data.Owner.MediaConnection.PageInfo, err
		})
	}
	slices.SortStableFunc(photos, func(a, b item) int { return cmp.Or(a.at.Compare(b.at), cmp.Compare(a.ID, b.ID)) })
	c.mu.Lock()
	defer c.mu.Unlock()
	list.photos, list.err, list.read = photos, err, time.Now()
	if err != nil && c.photos[a.ID] == list {
		delete(c.photos, a.ID)
	}
	close(list.done)
}

func (c *Client) Photos(ctx context.Context, album string) ([]Photo, error) {
	items, err := c.items(ctx, album)
	if err != nil {
		return nil, err
	}
	return shownPhotos(items), nil
}

func (c *Client) photo(ctx context.Context, album, id string) (item, error) {
	if _, err := c.listed(album); err != nil {
		return item{}, err
	}
	if p, ok := c.posted(album, id); ok {
		return p, nil
	}
	items, err := c.items(ctx, album)
	if err != nil {
		return item{}, err
	}
	i := slices.IndexFunc(items, func(p item) bool { return p.ID == id })
	if i < 0 {
		return item{}, ErrMissing
	}
	return items[i], nil
}

// posted spares the posts' pictures a wait for the lists of all their albums.
func (c *Client) posted(album, id string) (item, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, p := range c.posts {
		if p.page != album && p.event != album {
			continue
		}
		if i := slices.IndexFunc(p.photos, func(p item) bool { return p.ID == id }); i >= 0 {
			return p.photos[i], true
		}
	}
	return item{}, false
}

func (c *Client) Cover(ctx context.Context, id string) ([]byte, error) {
	a, err := c.listed(id)
	if err != nil {
		return nil, err
	}
	if a.cover == "" {
		return nil, ErrMissing
	}
	return c.picture(ctx, a.cover)
}

func (c *Client) Picture(ctx context.Context, album, id, size string) ([]byte, error) {
	p, err := c.photo(ctx, album, id)
	if err != nil {
		return nil, err
	}
	if size == "thumb" {
		return c.sized(ctx, p, "/square_small.jpg")
	}
	return c.sized(ctx, p, maxSide(pictureSides[size]))
}

func maxSide(side int) string {
	return fmt.Sprintf("/dyn/max_D/%d-%d", side, side)
}

// The first request for a size is answered with a redirect, once the picture is made.
func (c *Client) sized(ctx context.Context, p item, size string) ([]byte, error) {
	address := pictureSize.ReplaceAllString(p.picture, size)
	for try := range pictureTries {
		data, err := c.picture(ctx, address)
		if !errors.Is(err, errNotMade) {
			return data, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(try) * pictureWait):
		}
	}
	return nil, errNotMade
}

func (c *Client) file(ctx context.Context, p item, part string) (*http.Response, error) {
	res, err := c.media(ctx, p.original, part)
	if err != nil {
		return nil, err
	}
	switch res.StatusCode {
	case http.StatusOK, http.StatusPartialContent, http.StatusRequestedRangeNotSatisfiable:
		return res, nil
	}
	res.Body.Close()
	return nil, fmt.Errorf("vidigami original: %s", res.Status)
}

func (c *Client) Video(ctx context.Context, album, id, part string) (*http.Response, error) {
	p, err := c.photo(ctx, album, id)
	if err != nil {
		return nil, err
	}
	if !p.video {
		return nil, ErrMissing
	}
	return c.file(ctx, p, part)
}

func (c *Client) Original(ctx context.Context, album, id string) (*http.Response, error) {
	p, err := c.photo(ctx, album, id)
	if err != nil {
		return nil, err
	}
	if p.video {
		return nil, ErrMissing
	}
	res, err := c.file(ctx, p, "")
	if err == nil {
		// Vidigami names every original application/octet-stream.
		file := bufio.NewReader(res.Body)
		start, _ := file.Peek(512)
		if kind := http.DetectContentType(start); strings.HasPrefix(kind, "image/") {
			res.Header.Set("Content-Type", kind)
			res.Body = struct {
				io.Reader
				io.Closer
			}{file, res.Body}
			return res, nil
		}
		res.Body.Close()
		err = errors.New("vidigami original: not an image")
	}
	slog.Warn("no vidigami original, sending the largest picture", "error", err)
	data, err := c.sized(ctx, p, maxSide(largestPicture))
	if err != nil {
		return nil, err
	}
	h := http.Header{}
	h.Set("Content-Type", http.DetectContentType(data))
	h.Set("Content-Length", strconv.Itoa(len(data)))
	return &http.Response{StatusCode: http.StatusOK, Header: h, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
}

func (c *Client) Taken(ctx context.Context, album, id string) (string, error) {
	p, err := c.photo(ctx, album, id)
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	taken, ok := c.taken[album+"\n"+id]
	c.mu.Unlock()
	if ok {
		return taken, nil
	}
	at, err := c.cameraTime(ctx, p)
	if err != nil {
		return "", err
	}
	if !at.IsZero() {
		taken = at.Format("2006-01-02T15:04:05")
	}
	c.mu.Lock()
	c.taken[album+"\n"+id] = taken
	c.mu.Unlock()
	return taken, nil
}
