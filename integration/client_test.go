//go:build integration

package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"
)

const (
	adminName = "admin"
	password  = "integration-only"
)

var client = &http.Client{Timeout: 40 * time.Second}

// song is the part of a Subsonic song that the tests read.
type song struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Artist      string `json:"artist"`
	ArtistID    string `json:"artistId"`
	AlbumArtist string `json:"displayAlbumArtist"`
	Album       string `json:"album"`
	AlbumID     string `json:"albumId"`
	Genre       string `json:"genre"`
	Track       int    `json:"track"`
	Duration    int    `json:"duration"`
}

type subsonicResponse struct {
	Status string `json:"status"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
	SimilarSongs struct {
		Song []song `json:"song"`
	} `json:"similarSongs2"`
	Search struct {
		Song []song `json:"song"`
	} `json:"searchResult3"`
	ScanStatus struct {
		Scanning bool `json:"scanning"`
		Count    int  `json:"count"`
	} `json:"scanStatus"`
	Playlist struct {
		ID string `json:"id"`
	} `json:"playlist"`
}

// api calls Navidrome's native API as the admin and decodes the answer into out, if given.
func api(t *testing.T, s *server, token, method, path string, body, out any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, s.url+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("X-ND-Authorization", "Bearer "+token)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("%s %s: %s: %s", method, path, res.Status, b)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatalf("%s %s: %v: %s", method, path, err, b)
		}
	}
}

// subsonic calls one Subsonic endpoint as user.
func subsonic(t *testing.T, s *server, user, endpoint string, params url.Values) subsonicResponse {
	t.Helper()
	query := url.Values{"u": {user}, "p": {password}, "v": {"1.16.1"}, "c": {"integration"}, "f": {"json"}}
	for k, v := range params {
		query[k] = v
	}
	res, err := client.Get(s.url + "/rest/" + endpoint + "?" + query.Encode())
	if err != nil {
		t.Fatalf("%s: %v", endpoint, err)
	}
	defer res.Body.Close()
	var body struct {
		Response subsonicResponse `json:"subsonic-response"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatalf("%s: %s: %v", endpoint, res.Status, err)
	}
	if body.Response.Status != "ok" {
		message := res.Status
		if body.Response.Error != nil {
			message = body.Response.Error.Message
		}
		t.Fatalf("%s: %s", endpoint, message)
	}
	return body.Response
}

// harness is a set-up server: an admin, a scanned library and both plugins enabled.
type harness struct {
	*server
	t       *testing.T // the test that owns the server
	token   string
	songs   []song // every song the admin can see
	applied map[string]string
}

// newHarness starts a server and brings it to the point where radio can be asked for. The
// artist-radio plugin is enabled only when it is in agents.
func newHarness(t *testing.T, binary, agents string, withRadio bool) *harness {
	t.Helper()
	tracks := library()
	h := &harness{server: startServer(t, binary, agents, tracks), t: t}

	var login struct {
		Token string `json:"token"`
	}
	api(t, h.server, "", http.MethodPost, "/auth/createAdmin", map[string]string{"username": adminName, "password": password}, nil)
	api(t, h.server, "", http.MethodPost, "/auth/login", map[string]string{"username": adminName, "password": password}, &login)
	h.token = login.Token
	h.waitForScan(t, len(tracks))
	h.songs = h.allSongs(t, adminName)

	poll(t, "plugins to be found", func() (bool, error) {
		var plugins []struct {
			ID string `json:"id"`
		}
		api(t, h.server, h.token, http.MethodGet, "/api/plugin", nil, &plugins)
		if len(plugins) == 2 {
			return true, nil
		}
		api(t, h.server, h.token, http.MethodPost, "/api/plugin/rescan", nil, nil)
		return false, fmt.Errorf("found %d", len(plugins))
	})
	h.configureAgent(t, false)
	h.updatePlugin(t, "fakeagent", map[string]any{"enabled": true})
	if withRadio {
		h.updatePlugin(t, "artist-radio", map[string]any{"allUsers": true, "enabled": true})
		h.applied = map[string]string{}
	}
	return h
}

func (h *harness) updatePlugin(t *testing.T, id string, change map[string]any) {
	t.Helper()
	api(t, h.server, h.token, http.MethodPut, "/api/plugin/"+id, change, nil)
}

func (h *harness) configureAgent(t *testing.T, throttle bool) {
	t.Helper()
	similar, top := agentData()
	data, err := json.Marshal(map[string]any{"similar": similar, "top": top})
	if err != nil {
		t.Fatal(err)
	}
	config, err := json.Marshal(map[string]any{"data": string(data), "throttle": throttle})
	if err != nil {
		t.Fatal(err)
	}
	h.updatePlugin(t, "fakeagent", map[string]any{"config": string(config)})
}

// configure sets the artist-radio options that differ from the defaults.
func (h *harness) configure(t *testing.T, options map[string]any) {
	t.Helper()
	if options == nil {
		options = map[string]any{}
	}
	config, err := json.Marshal(options)
	if err != nil {
		t.Fatal(err)
	}
	if h.applied["config"] == string(config) {
		return
	}
	h.updatePlugin(t, "artist-radio", map[string]any{"config": string(config)})
	h.applied["config"] = string(config)
}

func (h *harness) waitForScan(t *testing.T, songs int) {
	t.Helper()
	poll(t, "library scan", func() (bool, error) {
		status := subsonic(t, h.server, adminName, "getScanStatus", nil).ScanStatus
		return !status.Scanning && status.Count >= songs, fmt.Errorf("%d of %d songs", status.Count, songs)
	})
}

func (h *harness) allSongs(t *testing.T, user string) []song {
	t.Helper()
	return subsonic(t, h.server, user, "search3", url.Values{
		"query": {""}, "songCount": {"2000"}, "artistCount": {"0"}, "albumCount": {"0"},
	}).Search.Song
}

// find returns the song with this artist and title.
func (h *harness) find(t *testing.T, artist, title string) song {
	t.Helper()
	for _, s := range h.songs {
		if s.Artist == artist && s.Title == title {
			return s
		}
	}
	t.Fatalf("no song %q by %s in the library", title, artist)
	return song{}
}

func (h *harness) artistID(t *testing.T, artist string) string {
	t.Helper()
	return h.find(t, artist, artistTitle(artist)).ArtistID
}

// artistTitle is a title that the library has for each artist the tests start radio from.
func artistTitle(artist string) string {
	if artist == chosenArtist {
		return "Breakwater"
	}
	return artist + " Song 1"
}

// radio asks for similar songs to an artist, song, album or playlist ID, and logs the time taken.
func (h *harness) radio(t *testing.T, user, id string, count int) []song {
	t.Helper()
	songs, _ := h.timedRadio(t, user, id, count)
	return songs
}

func (h *harness) timedRadio(t *testing.T, user, id string, count int) ([]song, time.Duration) {
	t.Helper()
	start := time.Now()
	songs := subsonic(t, h.server, user, "getSimilarSongs2", url.Values{"id": {id}, "count": {strconv.Itoa(count)}}).SimilarSongs.Song
	took := time.Since(start)
	t.Logf("radio of %d: %d songs in %v", count, len(songs), took.Round(time.Millisecond))
	return songs, took
}
