package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/deploykitdev/deploykit"
	dkhttp "github.com/deploykitdev/deploykit/http"
	"github.com/deploykitdev/deploykit/internal/sqlitetest"
	"github.com/deploykitdev/deploykit/sqlite"
)

func TestUserAvatarUpdate(t *testing.T) {
	t.Parallel()

	url, dataDir := startServer(t)
	mustCreateUserWithPassword(t, dataDir, "jo@example.com", "correct horse battery staple")
	client := mustLogIn(t, url, "jo@example.com", "correct horse battery staple")

	const tooLarge = `{"error":{"code":"invalid","message":"Check the fields below.",` +
		`"fields":{"avatar":[{"code":"too_long","message":"Use a picture of at most 5 MB.","params":{"max":5}}]}}}` + "\n"
	for _, tt := range []struct {
		name, body, want string
	}{
		{"ErrTooLarge", strings.Repeat("a", deploykit.MaxAvatarUploadLen+1), tooLarge},
		{
			"ErrNotPicture",
			`<svg xmlns="http://www.w3.org/2000/svg"/>`,
			`{"error":{"code":"invalid","message":"Check the fields below.",` +
				`"fields":{"avatar":[{"code":"invalid","message":"Use a JPEG, PNG or WebP picture."}]}}}` + "\n",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resp := mustDo(t, client, http.MethodPut, url+"/api/user/avatar", tt.body)
			if got, want := resp.StatusCode, http.StatusBadRequest; got != want {
				t.Fatalf("status=%d, want %d", got, want)
			}
			if got := mustBody(t, resp); got != tt.want {
				t.Fatalf("body=%s, want %s", got, tt.want)
			}
			if got := mustSessionUser(t, client, url).AvatarURL; got != "" {
				t.Fatalf("avatarUrl=%q, want none", got)
			}
		})
	}

	t.Run("ErrTooLargeBeforeItIsReadInFull", func(t *testing.T) {
		body, upload := io.Pipe()
		go io.WriteString(upload, strings.Repeat("a", deploykit.MaxAvatarUploadLen+1))
		req, err := http.NewRequest(http.MethodPut, url+"/api/user/avatar", body)
		if err != nil {
			t.Fatal(err)
		}
		req.ContentLength = 3 * deploykit.MaxAvatarUploadLen
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if got := mustBody(t, resp); resp.StatusCode != http.StatusBadRequest || got != tooLarge {
			t.Fatalf("status=%d body=%s, want %d %s", resp.StatusCode, got, http.StatusBadRequest, tooLarge)
		}
	})

	t.Run("OK", func(t *testing.T) {
		first := mustSetAvatar(t, client, url, mustAvatarPicture(t, "image/jpeg"), "")
		if !strings.HasPrefix(first.AvatarURL, "/storage/public/avatars/user_") || !strings.HasSuffix(first.AvatarURL, ".jpg") {
			t.Fatalf("avatarUrl=%q, want a public JPEG under avatars/", first.AvatarURL)
		}
		mustAvatarFile(t, url+first.AvatarURL, "image/jpeg")
		if got := mustSessionUser(t, client, url).AvatarURL; got != first.AvatarURL {
			t.Fatalf("session's avatarUrl=%q, want %q", got, first.AvatarURL)
		}

		second := mustSetAvatar(t, client, url, mustAvatarPicture(t, "image/png"), "application/json")
		if second.AvatarURL == first.AvatarURL || !strings.HasSuffix(second.AvatarURL, ".png") {
			t.Fatalf("avatarUrl=%q, want a new PNG", second.AvatarURL)
		}
		mustAvatarFile(t, url+second.AvatarURL, "image/png")
		if got := mustSessionUser(t, client, url).AvatarURL; got != second.AvatarURL {
			t.Fatalf("session's avatarUrl=%q, want %q", got, second.AvatarURL)
		}
		mustError(t, mustDo(t, http.DefaultClient, http.MethodGet, url+first.AvatarURL, ""), http.StatusNotFound, "File not found.")
	})
}

func TestUserAvatarDelete(t *testing.T) {
	t.Parallel()

	url, dataDir := startServer(t)
	mustCreateUserWithPassword(t, dataDir, "jo@example.com", "correct horse battery staple")
	client := mustLogIn(t, url, "jo@example.com", "correct horse battery staple")
	set := mustSetAvatar(t, client, url, mustAvatarPicture(t, "image/jpeg"), "")

	for range 2 {
		user := mustDecodeUser(t, mustDo(t, client, http.MethodDelete, url+"/api/user/avatar", ""))
		if user.AvatarURL != "" || user.Email != "jo@example.com" {
			t.Fatalf("user=%+v, want Jo without an avatar", user)
		}
	}
	if got := mustSessionUser(t, client, url).AvatarURL; got != "" {
		t.Fatalf("session's avatarUrl=%q, want none", got)
	}
	mustError(t, mustDo(t, http.DefaultClient, http.MethodGet, url+set.AvatarURL, ""), http.StatusNotFound, "File not found.")
}

func TestUserAvatarUpdate_HangUpsLeaveOneFilePerAvatar(t *testing.T) {
	t.Parallel()

	// Every request to the avatar's route is logged once its handler has
	// returned, whether or not its client stayed for the answer.
	var handled, sent atomic.Int64
	dataDir := newDataDir(t)
	url := startServerLogging(t, dataDir, noEnv, func(line string) {
		if strings.Contains(line, "msg=request") && strings.Contains(line, "path=/api/user/avatar") {
			handled.Add(1)
		}
	})
	db := sqlitetest.MustOpen(t, filepath.Join(dataDir, "deploykit.db"))
	host := strings.TrimPrefix(url, "http://")
	picture := mustJPEGPicture(t)
	change := func(tb testing.TB, client *http.Client, method string) {
		var body io.Reader
		if method == http.MethodPut {
			body = bytes.NewReader(picture)
		}
		req, err := http.NewRequest(method, url+"/api/user/avatar", body)
		if err != nil {
			tb.Error(err)
			return
		}
		sent.Add(1)
		resp, err := client.Do(req)
		if err != nil {
			tb.Error(err)
			return
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			tb.Errorf("%s: status=%d", method, resp.StatusCode)
		}
	}
	hangUpAfter := func(tb testing.TB, token string, body []byte) {
		conn, err := net.Dial("tcp", host)
		if err != nil {
			tb.Error(err)
			return
		}
		defer conn.Close()
		sent.Add(1)
		fmt.Fprintf(conn, "PUT /api/user/avatar HTTP/1.1\r\nHost: %s\r\nCookie: %s=%s\r\nContent-Length: %d\r\n\r\n", host, sessionCookie, token, len(picture))
		conn.Write(body)
		time.Sleep(time.Millisecond)
	}

	type user struct {
		client *http.Client
		token  string
	}
	users := make([]user, 4)
	for i := range users {
		email := "user" + strconv.Itoa(i) + "@example.com"
		mustAddUserWithPassword(t, db, email, "correct horse battery staple")
		client := newClient(t)
		users[i] = user{client, mustLogInFrom(t, client, url, email, "10.0.0."+strconv.Itoa(i+1))}
		change(t, client, http.MethodPut)
	}

	var wg sync.WaitGroup
	for _, u := range users {
		for _, body := range [][]byte{nil, picture[:len(picture)/2], picture} {
			wg.Go(func() { hangUpAfter(t, u.token, body) })
		}
		wg.Go(func() { change(t, u.client, http.MethodPut) })
		wg.Go(func() { change(t, u.client, http.MethodDelete) })
	}
	wg.Wait()

	mustEventually(t, "every request to be handled", func() bool { return handled.Load() == sent.Load() })

	mustOneFilePerAvatar(t, db)
	for _, u := range users {
		if a := mustSessionUser(t, u.client, url).AvatarURL; a != "" {
			resp := mustDo(t, http.DefaultClient, http.MethodGet, url+a, "")
			if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/") {
				t.Fatalf("GET %s: status=%d Content-Type=%q, want an image", a, resp.StatusCode, resp.Header.Get("Content-Type"))
			}
		}
	}
}

func TestUserAvatarUpdate_ErrRateLimit(t *testing.T) {
	t.Parallel()
	url, dataDir := startServer(t)
	mustCreateUserWithPassword(t, dataDir, "jo@example.com", "correct horse battery staple")
	client := mustLogIn(t, url, "jo@example.com", "correct horse battery staple")
	picture := mustJPEGPicture(t)

	for range 9 {
		mustDo(t, client, http.MethodPut, url+"/api/user/avatar", "not a picture")
	}
	tenth := mustSetAvatar(t, client, url, picture, "")
	resp := mustDo(t, client, http.MethodPut, url+"/api/user/avatar", string(picture))
	if got, want := resp.Header.Get("Retry-After"), "60"; got != want {
		t.Fatalf("Retry-After=%q, want %q", got, want)
	}
	e := mustError(t, resp, http.StatusTooManyRequests, "Too many attempts. Try again in 60 seconds.")
	if e.Code != deploykit.ETOOMANYREQUESTS || e.Params["seconds"] != float64(60) || e.Fields != nil {
		t.Fatalf("error=%+v, want too_many_requests with seconds=60", e)
	}

	if got := mustSessionUser(t, client, url).AvatarURL; got != tenth.AvatarURL {
		t.Fatalf("avatarUrl=%q, want the 10th's, %q", got, tenth.AvatarURL)
	}
	mustAvatarFile(t, url+tenth.AvatarURL, "image/jpeg")
}

// FileStorage can't list files, so
// they are counted with a read of the files table.
func mustOneFilePerAvatar(tb testing.TB, db *sqlite.DB) {
	tb.Helper()
	ctx := context.Background()
	files := sqlite.NewPublicFileStorage(db, dkhttp.PublicFilesPath)
	users, _, err := sqlite.NewUserService(db).FindUsers(ctx, deploykit.UserFilter{})
	if err != nil {
		tb.Fatal(err)
	}
	avatars := 0
	for _, user := range users {
		if user.AvatarKey == "" {
			continue
		}
		avatars++
		rc, _, err := files.Open(ctx, user.AvatarKey)
		if err != nil {
			tb.Fatalf("open %s: %v", user.AvatarKey, err)
		}
		rc.Close()
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		tb.Fatal(err)
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM files`).Scan(&n); err != nil {
		tb.Fatal(err)
	}
	if n != avatars {
		tb.Fatalf("files=%d, but %d users have an avatar", n, avatars)
	}
}

func mustLogInFrom(tb testing.TB, client *http.Client, url, email, from string) string {
	tb.Helper()
	req, err := http.NewRequest(http.MethodPost, url+"/api/session", strings.NewReader(fmt.Sprintf(`{"email":%q,"password":"correct horse battery staple"}`, email)))
	if err != nil {
		tb.Fatal(err)
	}
	req.Header.Set("X-Forwarded-For", from)
	resp, err := client.Do(req)
	if err != nil {
		tb.Fatal(err)
	}
	body := mustBody(tb, resp)
	cookie := findCookie(resp, sessionCookie)
	if resp.StatusCode != http.StatusCreated || cookie == nil {
		tb.Fatalf("log in as %s: status=%d: %s", email, resp.StatusCode, body)
	}
	return cookie.Value
}

func mustJPEGPicture(tb testing.TB) []byte {
	tb.Helper()
	m := image.NewRGBA(image.Rect(0, 0, 300, 200))
	for i := range m.Pix {
		m.Pix[i] = uint8(i)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, m, nil); err != nil {
		tb.Fatal(err)
	}
	return buf.Bytes()
}

func mustSetAvatar(tb testing.TB, client *http.Client, url string, picture []byte, contentType string) *deploykit.User {
	tb.Helper()
	req, err := http.NewRequest(http.MethodPut, url+"/api/user/avatar", bytes.NewReader(picture))
	if err != nil {
		tb.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := client.Do(req)
	if err != nil {
		tb.Fatal(err)
	}
	return mustDecodeUser(tb, resp)
}

func mustDecodeUser(tb testing.TB, resp *http.Response) *deploykit.User {
	tb.Helper()
	body := mustBody(tb, resp)
	if resp.StatusCode != http.StatusOK {
		tb.Fatalf("status=%d, want %d: %s", resp.StatusCode, http.StatusOK, body)
	}
	if !strings.Contains(body, `"avatarUrl"`) || strings.Contains(body, "avatarKey") {
		tb.Fatalf("body=%s, want avatarUrl and no avatarKey", body)
	}
	var user deploykit.User
	if err := json.Unmarshal([]byte(body), &user); err != nil {
		tb.Fatal(err)
	}
	return &user
}

func mustSessionUser(tb testing.TB, client *http.Client, url string) *deploykit.User {
	tb.Helper()
	resp := mustDo(tb, client, http.MethodGet, url+"/api/session", "")
	body := mustBody(tb, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"avatarUrl"`) || strings.Contains(body, "avatarKey") {
		tb.Fatalf("status=%d body=%s, want 200 with avatarUrl and no avatarKey", resp.StatusCode, body)
	}
	var session deploykit.Session
	if err := json.Unmarshal([]byte(body), &session); err != nil {
		tb.Fatal(err)
	}
	return session.User
}

func mustAvatarFile(tb testing.TB, url, contentType string) {
	tb.Helper()
	resp := mustDo(tb, http.DefaultClient, http.MethodGet, url, "")
	if resp.StatusCode != http.StatusOK {
		tb.Fatalf("GET %s: status=%d, want %d: %s", url, resp.StatusCode, http.StatusOK, mustBody(tb, resp))
	}
	for name, want := range map[string]string{
		"Content-Type":        contentType,
		"Cache-Control":       "public, max-age=31536000, immutable",
		"Content-Disposition": "",
	} {
		if got := resp.Header.Get(name); got != want {
			tb.Fatalf("%s=%q, want %q", name, got, want)
		}
	}
	config, format, err := image.DecodeConfig(strings.NewReader(mustBody(tb, resp)))
	if err != nil {
		tb.Fatal(err)
	}
	if "image/"+format != contentType || config.Width != deploykit.AvatarSize || config.Height != deploykit.AvatarSize {
		tb.Fatalf("avatar is %s %dx%d, want %s %dx%d", format, config.Width, config.Height, contentType, deploykit.AvatarSize, deploykit.AvatarSize)
	}
}

func mustAvatarPicture(tb testing.TB, contentType string) []byte {
	tb.Helper()
	m := image.NewNRGBA(image.Rect(0, 0, 600, 400))
	for y := range 400 {
		for x := range 600 {
			a := uint8(255)
			if contentType == "image/png" && x < 300 {
				a = 0
			}
			m.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), 200, a})
		}
	}
	var buf bytes.Buffer
	var err error
	if contentType == "image/png" {
		err = png.Encode(&buf, m)
	} else {
		err = jpeg.Encode(&buf, m, nil)
	}
	if err != nil {
		tb.Fatal(err)
	}
	return buf.Bytes()
}
