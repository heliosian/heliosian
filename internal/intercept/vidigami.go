package intercept

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"heliosian/internal/vidigami"
)

const (
	SampleVidigamiToken = "sample-vidigami-token"
	sampleVideo         = 5
	samplePostsAtOnce   = 15
)

var SampleSchool = vidigami.School{
	SpaceID: "school", OrganizationID: "sample-organization", OrganizationSlug: "sample",
	Categories: map[string]string{
		"Clubs": "Extra-Curriculars", "Events": "Events", "Overnights": "Camping & Trips",
		"Homerooms": "Classrooms", "Specials": "Specials", "Student Life": "Other",
	},
	Private: []string{"Staff Only"},
}

//go:embed clip.mp4
var sampleClip []byte

type sampleAlbum struct {
	id, name, topic, start string
	onPage                 string
	uncovered              bool
}

var sampleAlbums = []sampleAlbum{
	{name: "Lego Club", topic: "Clubs"},
	{name: "Chess Club", topic: "Clubs", uncovered: true},
	{name: "Harvest Fair", topic: "Events"},
	{name: "Harvest Fair: Pie Contest", topic: "Events", start: "2026-11-14", onPage: "sample-3"},
	{name: "Grandparents' Morning", topic: "Events", start: "2026-10-22", onPage: "sample-3"},
	{name: "Redwoods Overnight", topic: "Overnights"},
	{name: "Otters Homeroom", topic: "Homerooms"},
	{name: "Herons Homeroom", topic: "Homerooms"},
	{name: "Ceramics", topic: "Specials"},
	{name: "Spirit Week", topic: "Student Life"},
	{name: "Staff Retreat", topic: "Staff Only"},
}

func init() {
	for i := range sampleAlbums {
		sampleAlbums[i].id = fmt.Sprintf("sample-%d", i+1)
	}
}

type object = map[string]any

func Vidigami() (api, media http.Handler) {
	return http.HandlerFunc(vidigamiAPI), vidigamiMedia()
}

func sampleTokenSent(r *http.Request) bool {
	return r.Header.Get("Authorization") == "Bearer "+SampleVidigamiToken
}

func vidigamiAPI(w http.ResponseWriter, r *http.Request) {
	var calls []struct {
		OperationName string         `json:"operationName"`
		Query         string         `json:"query"`
		Variables     map[string]any `json:"variables"`
	}
	if !sampleTokenSent(r) {
		http.Error(w, "[]", http.StatusUnauthorized)
		return
	}
	if json.NewDecoder(r.Body).Decode(&calls) != nil || len(calls) != 1 || !strings.HasPrefix(calls[0].Query, "query "+calls[0].OperationName+"(") || r.Header.Get("Space-Id") != SampleSchool.SpaceID {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	call := calls[0]
	var data object
	switch call.OperationName {
	case "GetSpace":
		data = object{"space": object{"pagesConnection": object{"totalCount": len(samplePages())}}}
	case "GetExplorePages":
		nodes := samplePages()
		data = object{"space": object{"pagesConnection": object{"nodes": nodes, "totalCount": len(nodes), "pageInfo": samplePart(len(nodes), len(nodes))}}}
	case "GetPageEventsList":
		edges := []any{}
		for i, a := range sampleAlbums {
			if a.onPage == call.Variables["pageId"] {
				edges = append(edges, object{"node": object{"id": a.id, "name": a.name, "startsAt": a.start + "T18:00:00.000Z", "mediaConnection": sampleCover(i),
					"pagesConnection": object{"nodes": []any{object{"id": a.onPage, "year": 2027, "topics": []any{object{"name": a.topic}}}}}}})
			}
		}
		data = object{"page": object{"eventsConnection": object{"edges": edges, "pageInfo": samplePart(len(edges), len(edges))}}}
	case "GetPostCards":
		data = object{"space": object{"postsConnection": samplePosts(call.Variables["after"])}}
	case "GetPageMedia", "GetEventMedia":
		i := slices.IndexFunc(sampleAlbums, func(a sampleAlbum) bool { return a.id == call.Variables["id"] })
		nodes := []any{}
		for n := range samplePhotoCount(i) {
			nodes = append(nodes, samplePhoto(i*5, n))
		}
		data = object{"owner": object{"mediaConnection": object{"nodes": nodes, "pageInfo": samplePart(len(nodes), len(nodes))}}}
	}
	writeJSON(w, []any{object{"data": data}})
}

func samplePages() []any {
	nodes := []any{}
	for i, a := range sampleAlbums {
		if a.onPage != "" {
			continue
		}
		events := 0
		for _, other := range sampleAlbums {
			if other.onPage == a.id {
				events++
			}
		}
		nodes = append(nodes, object{"id": a.id, "name": a.name, "year": 2027, "topics": []any{object{"name": a.topic}},
			"eventsConnection": object{"totalCount": events}, "mediaConnection": sampleCover(i)})
	}
	return nodes
}

func samplePhotoCount(i int) int {
	return 24 + i*13
}

func sampleCover(i int) object {
	nodes := []any{object{"url": fmt.Sprintf("https://%s/%d/0/square_small.jpg?organization-id=o", vidigami.MediaHost, i*7)}}
	if sampleAlbums[i].uncovered {
		nodes = []any{}
	}
	return object{"totalCount": samplePhotoCount(i), "nodes": nodes}
}

func samplePart(end, total int) object {
	return object{"hasNextPage": end < total, "endCursor": base64.StdEncoding.EncodeToString([]byte(strconv.Itoa(end)))}
}

func samplePosts(after any) object {
	text, _ := after.(string)
	from, _ := base64.StdEncoding.DecodeString(text)
	start, _ := strconv.Atoi(string(from))
	const posts = 40
	end := min(start+samplePostsAtOnce, posts)
	edges := []any{}
	for i := start; i < end; i++ {
		at := i * 7 % (len(sampleAlbums) - 1)
		a := sampleAlbums[at]
		page, event := a.id, any(nil)
		if a.onPage != "" {
			page, event = a.onPage, object{"id": a.id}
		}
		count := []int{47, 1, 2, 3, 12}[i%5]
		photos := []any{}
		for n := range min(5, count) {
			photos = append(photos, samplePhoto(at*5, (i*2+n)%24))
		}
		by := [][2]string{{"Rosalind", "Vega"}, {"Theo", "Lindqvist"}, {"Marguerite", "Okafor"}, {"", ""}}[i%4]
		said := ""
		if i%6 == 0 {
			said = "The first quiet morning of the week, and everybody found something to build."
		}
		edges = append(edges, object{"node": object{"id": fmt.Sprintf("post-%d", i), "description": said, "page": object{"id": page}, "event": event,
			"createdAt": time.Date(2026, time.December, 18-i*3, 20, 0, 0, 0, time.UTC).Format(time.RFC3339),
			"creator":   object{"firstName": by[0], "lastName": by[1]}, "mediaConnection": object{"totalCount": count, "nodes": photos}}})
	}
	return object{"edges": edges, "pageInfo": samplePart(end, posts)}
}

func samplePhoto(seed, n int) object {
	width, height := sampleShape(seed + n)
	address := fmt.Sprintf("https://%s/%d/%d/", vidigami.MediaHost, seed, n)
	p := object{"id": fmt.Sprintf("photo-%d", n), "type": "IMAGE", "status": "AVAILABLE", "width": width, "height": height,
		"capturedAt": sampleTaken(n).Format(time.RFC3339), "picture": address + "dyn/max_D/1344-1344?organization-id=o", "original": address + "original?organization-id=o"}
	if n == sampleVideo {
		p["type"], p["width"], p["height"], p["duration"], p["original"] = "VIDEO", 640, 360, 4000, address+"clip?organization-id=o"
	}
	return p
}

func sampleTaken(n int) time.Time {
	return time.Date(2026, time.October, 5+n/9, 15, 55, n%9, 0, time.UTC)
}

func sampleShape(n int) (width, height int) {
	shapes := [][2]int{{1600, 1200}, {1600, 1200}, {1200, 1600}, {1600, 1067}, {1600, 1200}, {1200, 1600}, {1600, 900}}
	shape := shapes[n%len(shapes)]
	return shape[0], shape[1]
}

func vidigamiMedia() http.Handler {
	var mu sync.Mutex
	made := map[string]bool{}
	mux := http.NewServeMux()
	picture := func(path string, answer func(w http.ResponseWriter, r *http.Request, seed, n int)) {
		mux.HandleFunc("GET /{seed}/{n}/"+path, func(w http.ResponseWriter, r *http.Request) {
			seed, _ := strconv.Atoi(r.PathValue("seed"))
			n, _ := strconv.Atoi(r.PathValue("n"))
			if !sampleTokenSent(r) {
				http.Error(w, "no", http.StatusUnauthorized)
				return
			}
			answer(w, r, seed, n)
		})
	}
	picture("square_small.jpg", func(w http.ResponseWriter, r *http.Request, seed, n int) {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(SamplePicture((seed+n)%SamplePhotos+1, 384, 384))
	})
	picture("dyn/max_D/{size}", func(w http.ResponseWriter, r *http.Request, seed, n int) {
		mu.Lock()
		again := made[r.URL.Path]
		made[r.URL.Path] = true
		mu.Unlock()
		if !again {
			http.Redirect(w, r, "https://elsewhere.example.com/", http.StatusFound)
			return
		}
		text, _, _ := strings.Cut(r.PathValue("size"), "-")
		side, _ := strconv.Atoi(text)
		width, height := sampleShape(seed + n)
		scale := min(1, float64(side)/float64(max(width, height)))
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(SamplePicture((seed+n)%SamplePhotos+1, int(float64(width)*scale), int(float64(height)*scale)))
	})
	picture("original", func(w http.ResponseWriter, r *http.Request, seed, n int) {
		width, height := sampleShape(seed + n)
		file := SamplePicture((seed+n)%SamplePhotos+1, width, height)
		if n%3 == 1 {
			file = withCameraTime(file, sampleTaken(n))
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(file))
	})
	picture("clip", func(w http.ResponseWriter, r *http.Request, seed, n int) {
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(sampleClip))
	})
	return mux
}

func withCameraTime(picture []byte, at time.Time) []byte {
	order := binary.BigEndian
	field := func(b []byte, tag, kind uint16, count, value uint32) []byte {
		b = order.AppendUint16(order.AppendUint16(b, tag), kind)
		return order.AppendUint32(order.AppendUint32(b, count), value)
	}
	exif := order.AppendUint32(order.AppendUint16([]byte("MM"), 42), 8)
	exif = order.AppendUint32(field(order.AppendUint16(exif, 1), 0x8769, 4, 1, 26), 0)
	exif = field(order.AppendUint16(exif, 2), 0x9003, 2, 20, 56)
	exif = order.AppendUint32(field(exif, 0x9011, 2, 7, 76), 0)
	exif = append(exif, at.Format("2006:01:02 15:04:05")+"\x00-07:00\x00"...)
	segment := append([]byte("Exif\x00\x00"), exif...)
	head := append(slices.Clone(picture[:2]), 0xff, 0xe1)
	head = order.AppendUint16(head, uint16(len(segment)+2))
	return append(append(head, segment...), picture[2:]...)
}
