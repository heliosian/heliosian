package vidigami

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"

	"heliosian/internal/parallel"
)

const (
	albumsPerRequest = 100
	maxPageRequests  = 10
	maxAlbumRequests = 10
	postsPerRequest  = 50
	maxPostRequests  = 100
)

var schoolZone = func() *time.Location {
	zone, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		panic(err)
	}
	return zone
}()

type Album struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Start    string `json:"start"`
	Year     string `json:"year"`
	URL      string `json:"url"`
	Cover    bool   `json:"cover"`
}

type Post struct {
	ID     string  `json:"id"`
	Album  string  `json:"album"`
	By     string  `json:"by"`
	Day    string  `json:"day"`
	Text   string  `json:"text,omitempty"`
	Items  int     `json:"items"`
	Photos []Photo `json:"photos"`
}

type Listing struct {
	Albums []Album
	Posts  []Post
}

type album struct {
	Album
	page  bool
	cover string
}

type post struct {
	Post
	page, event string
	photos      []item
}

const pagesQuery = `query GetExplorePages($spaceId: ID!, $first: Int, $after: String) {
  space(id: $spaceId) {
    id
    pagesConnection(first: $first, after: $after) {
      nodes {
        id
        name
        year
        topics { id name }
        eventsConnection(types: [CURRENT, PAST]) { totalCount }
        mediaConnection(includeCollections: true, first: 1) { nodes { id url(format: IMAGE_SQUARE_S) } totalCount }
      }
      pageInfo { endCursor hasNextPage }
      totalCount
    }
  }
}`

const albumsQuery = `query GetPageEventsList($pageId: ID!, $first: Int, $after: String) {
  page(id: $pageId) {
    id
    eventsConnection(first: $first, after: $after, types: [CURRENT, PAST]) {
      edges {
        node {
          id
          name
          startsAt
          pagesConnection { nodes { id name year topics { id name } } }
          mediaConnection(first: 1) { nodes { id url(format: IMAGE_SQUARE_S) } totalCount }
        }
      }
      pageInfo { endCursor hasNextPage }
    }
  }
}`

const postsQuery = `query GetPostCards($spaceId: ID!, $first: Int, $after: String) {
  space(id: $spaceId) {
    id
    postsConnection(first: $first, after: $after) {
      edges {
        node {
          id
          description
          createdAt
          hidden
          reported
          page { id }
          event { id }
          creator { id firstName preferredName lastName }
          mediaConnection(first: 5) {
            totalCount
            ` + photoFields + `
          }
        }
      }
      pageInfo { endCursor hasNextPage }
    }
  }
}`

type pageInfo struct {
	EndCursor   string `json:"endCursor"`
	HasNextPage bool   `json:"hasNextPage"`
}

type cover struct {
	Nodes []struct {
		URL string `json:"url"`
	} `json:"nodes"`
	TotalCount int `json:"totalCount"`
}

func (c cover) address() string {
	if len(c.Nodes) == 0 {
		return ""
	}
	return c.Nodes[0].URL
}

type page struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Year   int    `json:"year"`
	Topics []struct {
		Name string `json:"name"`
	} `json:"topics"`
	EventsConnection struct {
		TotalCount int `json:"totalCount"`
	} `json:"eventsConnection"`
	MediaConnection cover `json:"mediaConnection"`
}

type event struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	StartsAt        string `json:"startsAt"`
	PagesConnection struct {
		Nodes []page `json:"nodes"`
	} `json:"pagesConnection"`
	MediaConnection cover `json:"mediaConnection"`
}

func follow(limit int, next func(after any) (pageInfo, error)) error {
	var after any
	for range limit {
		info, err := next(after)
		if err != nil {
			return err
		}
		if !info.HasNextPage {
			return nil
		}
		if info.EndCursor == "" || info.EndCursor == after {
			return errors.New("vidigami's list doesn't move on")
		}
		after = info.EndCursor
	}
	return errors.New("vidigami's list is longer than expected")
}

// Read loads the newest token, which another instance may have received, and every album, page and post.
func (c *Client) Read(ctx context.Context) (Listing, error) {
	if err := c.reload(ctx); err != nil {
		return Listing{}, err
	}
	token, err := c.current()
	if err != nil {
		return Listing{}, err
	}
	started := time.Now()
	var posts []post
	var postsErr error
	var reading sync.WaitGroup
	reading.Go(func() {
		posts, postsErr = parallel.Read(func() ([]post, error) { return c.readPosts(ctx, token) })
	})
	albums, err := c.readAlbums(ctx, token)
	reading.Wait()
	if err := errors.Join(err, postsErr); err != nil {
		return Listing{}, err
	}
	out := Listing{Albums: []Album{}, Posts: []Post{}}
	pages := map[string]bool{}
	for _, a := range albums {
		pages[a.ID] = a.page
		out.Albums = append(out.Albums, a.Album)
	}
	shown := []post{}
	for _, p := range posts {
		if !pages[p.page] {
			continue
		}
		p.Album = p.page
		if onPage, listed := pages[p.event]; listed && !onPage {
			p.Album = p.event
		}
		shown = append(shown, p)
		out.Posts = append(out.Posts, p.Post)
	}
	c.mu.Lock()
	c.albums, c.posts = albums, shown
	c.mu.Unlock()
	slog.Info("read vidigami", "albums", len(out.Albums), "posts", len(out.Posts), "seconds", int(time.Since(started).Seconds()))
	return out, nil
}

func (c *Client) readAlbums(ctx context.Context, token Token) ([]album, error) {
	pages, events := []page{}, []event{}
	total := 0
	err := follow(maxPageRequests, func(after any) (pageInfo, error) {
		var data struct {
			Space struct {
				PagesConnection struct {
					Nodes      []page   `json:"nodes"`
					PageInfo   pageInfo `json:"pageInfo"`
					TotalCount int      `json:"totalCount"`
				} `json:"pagesConnection"`
			} `json:"space"`
		}
		err := c.query(ctx, &c.lists, token, "GetExplorePages", pagesQuery, map[string]any{"spaceId": c.school.SpaceID, "first": albumsPerRequest, "after": after}, &data)
		pages = append(pages, data.Space.PagesConnection.Nodes...)
		total = data.Space.PagesConnection.TotalCount
		return data.Space.PagesConnection.PageInfo, err
	})
	if err != nil {
		return nil, err
	}
	if len(pages) == 0 || len(pages) < total {
		return nil, fmt.Errorf("vidigami gave %d of %d pages", len(pages), total)
	}
	seen := map[string]bool{}
	for _, p := range pages {
		if p.EventsConnection.TotalCount == 0 {
			continue
		}
		err := follow(maxAlbumRequests, func(after any) (pageInfo, error) {
			var data struct {
				Page struct {
					EventsConnection struct {
						Edges []struct {
							Node event `json:"node"`
						} `json:"edges"`
						PageInfo pageInfo `json:"pageInfo"`
					} `json:"eventsConnection"`
				} `json:"page"`
			}
			err := c.query(ctx, &c.lists, token, "GetPageEventsList", albumsQuery, map[string]any{"pageId": p.ID, "first": albumsPerRequest, "after": after}, &data)
			for _, edge := range data.Page.EventsConnection.Edges {
				if edge.Node.ID != "" && !seen[edge.Node.ID] {
					seen[edge.Node.ID] = true
					events = append(events, edge.Node)
				}
			}
			return data.Page.EventsConnection.PageInfo, err
		})
		if err != nil {
			return nil, err
		}
	}
	slices.SortStableFunc(events, func(a, b event) int {
		return cmp.Or(parseTime(b.StartsAt).Compare(parseTime(a.StartsAt)), strings.Compare(a.Name, b.Name))
	})
	slices.SortStableFunc(pages, func(a, b page) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	list := []album{}
	for _, e := range events {
		list = c.list(list, e.ID, e.Name, "/albums/"+url.PathEscape(e.ID), e.MediaConnection, parseTime(e.StartsAt), e.PagesConnection.Nodes, false)
	}
	for _, p := range pages {
		list = c.list(list, p.ID, p.Name, "/pages/"+url.PathEscape(p.ID)+"/", p.MediaConnection, time.Time{}, []page{p}, true)
	}
	return list, nil
}

func (c *Client) list(list []album, id, name, path string, media cover, start time.Time, on []page, isPage bool) []album {
	i := slices.IndexFunc(on, func(p page) bool { return c.category(p) != "" })
	if media.TotalCount == 0 || i < 0 {
		return list
	}
	a := album{page: isPage, cover: media.address(), Album: Album{
		ID: id, Name: cmp.Or(strings.TrimSpace(name), "Untitled"), Category: c.category(on[i]), Cover: media.address() != "",
		URL: Site + url.PathEscape(c.school.OrganizationSlug) + "/" + url.PathEscape(c.school.SpaceID) + path,
	}}
	if !start.IsZero() {
		a.Start = start.In(schoolZone).Format(time.DateOnly)
	}
	if year := on[i].Year; year != 0 {
		a.Year = fmt.Sprintf("%d - %d", year-1, year)
	}
	return append(list, a)
}

func (c *Client) category(p page) string {
	category := ""
	for _, topic := range p.Topics {
		if slices.Contains(c.school.Private, topic.Name) {
			return ""
		}
		category = cmp.Or(category, c.school.Categories[topic.Name])
	}
	return category
}

func (c *Client) readPosts(ctx context.Context, token Token) ([]post, error) {
	posts := []post{}
	seen := map[string]bool{}
	err := follow(maxPostRequests, func(after any) (pageInfo, error) {
		type owner struct {
			ID string `json:"id"`
		}
		var data struct {
			Space struct {
				PostsConnection struct {
					Edges []struct {
						Node struct {
							ID          string `json:"id"`
							Description string `json:"description"`
							CreatedAt   string `json:"createdAt"`
							Hidden      bool   `json:"hidden"`
							Reported    bool   `json:"reported"`
							Page        owner  `json:"page"`
							Event       owner  `json:"event"`
							Creator     struct {
								FirstName     string `json:"firstName"`
								PreferredName string `json:"preferredName"`
								LastName      string `json:"lastName"`
							} `json:"creator"`
							MediaConnection struct {
								TotalCount int         `json:"totalCount"`
								Nodes      []photoNode `json:"nodes"`
							} `json:"mediaConnection"`
						} `json:"node"`
					} `json:"edges"`
					PageInfo pageInfo `json:"pageInfo"`
				} `json:"postsConnection"`
			} `json:"space"`
		}
		err := c.query(ctx, &c.lists, token, "GetPostCards", postsQuery, map[string]any{"spaceId": c.school.SpaceID, "first": postsPerRequest, "after": after}, &data)
		for _, edge := range data.Space.PostsConnection.Edges {
			n := edge.Node
			photos := available(n.MediaConnection.Nodes)
			if n.ID == "" || seen[n.ID] || n.Hidden || n.Reported || len(photos) == 0 {
				continue
			}
			seen[n.ID] = true
			posts = append(posts, post{page: n.Page.ID, event: n.Event.ID, photos: photos, Post: Post{
				ID:     n.ID,
				Day:    n.CreatedAt,
				By:     strings.TrimSpace(cmp.Or(strings.TrimSpace(n.Creator.PreferredName), n.Creator.FirstName) + " " + n.Creator.LastName),
				Text:   strings.TrimSpace(n.Description),
				Items:  n.MediaConnection.TotalCount,
				Photos: shownPhotos(photos),
			}})
		}
		return data.Space.PostsConnection.PageInfo, err
	})
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(posts, func(a, b post) int { return parseTime(b.Day).Compare(parseTime(a.Day)) })
	for i, p := range posts {
		at, err := time.Parse(time.RFC3339, p.Day)
		if err != nil {
			return nil, errors.New("vidigami gave a post an unreadable time")
		}
		posts[i].Day = at.In(schoolZone).Format(time.DateOnly)
	}
	return posts, nil
}

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}
