package googlephotos

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	ShareHost   = "photos.app.goo.gl"
	AlbumHost   = "photos.google.com"
	PictureHost = "lh3.googleusercontent.com"

	albumPageMax = 8 << 20
	addressFresh = 25 * time.Minute
)

var ErrNoAlbum = errors.New("the link opens no shared Google Photos album")

var previewPicture = regexp.MustCompile(`<meta property="og:image" content="([^"]+)"`)

var albumClient = &http.Client{
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		if !SharedAlbum(req.URL.String()) {
			return ErrNoAlbum
		}
		return nil
	},
}

var pictureClient = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func SharedAlbum(address string) bool {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	return u.Host == ShareHost && len(u.Path) > 1 || u.Host == AlbumHost && strings.HasPrefix(u.Path, "/share/")
}

type coverAddress struct {
	picture string
	read    time.Time
}

type Covers struct {
	mu        sync.Mutex
	addresses map[string]coverAddress
}

func (c *Covers) Read(ctx context.Context, album string, side int) ([]byte, error) {
	picture, err := c.address(ctx, album)
	if err != nil {
		return nil, err
	}
	return fetched(ctx, pictureClient, fmt.Sprintf("%s=w%d-h%d-c-rw", picture, side, side), pictureMax)
}

func (c *Covers) address(ctx context.Context, album string) (string, error) {
	c.mu.Lock()
	held, ok := c.addresses[album]
	c.mu.Unlock()
	if ok && time.Since(held.read) < addressFresh {
		return held.picture, nil
	}
	picture, err := coverOf(ctx, album)
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.addresses == nil {
		c.addresses = map[string]coverAddress{}
	}
	c.addresses[album] = coverAddress{picture: picture, read: time.Now()}
	return picture, nil
}

func coverOf(ctx context.Context, album string) (string, error) {
	if !SharedAlbum(album) {
		return "", ErrNoAlbum
	}
	page, err := fetched(ctx, albumClient, album, albumPageMax)
	if err != nil {
		return "", err
	}
	named := previewPicture.FindSubmatch(page)
	if named == nil {
		return "", ErrNoAlbum
	}
	picture := html.UnescapeString(string(named[1]))
	if !strings.HasPrefix(picture, "https://"+PictureHost+"/") {
		return "", ErrNoAlbum
	}
	slash := strings.LastIndex(picture, "/")
	if size := strings.LastIndex(picture, "="); size > slash {
		picture = picture[:size]
	}
	return picture, nil
}

func fetched(ctx context.Context, client *http.Client, address string, most int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, ErrNoAlbum
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("google photos album: %s", res.Status)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, most+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > most {
		return nil, fmt.Errorf("google photos album answered more than %d bytes", most)
	}
	return body, nil
}
