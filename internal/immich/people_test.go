package immich

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPeoplePagesAndBigBody(t *testing.T) {
	pad := strings.Repeat("x", 400)
	pages := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pages++
		if r.URL.Query().Get("withHidden") != "true" {
			t.Errorf("withHidden missing: %s", r.URL.RawQuery)
		}
		var b strings.Builder
		b.WriteString(`{"people":[`)
		n := 300
		for i := 0; i < n; i++ {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(`{"id":"p","name":"n","isHidden":false,"otherPeople":["` + pad + `"]}`)
		}
		b.WriteString(`],"hasNextPage":` + map[bool]string{true: "true", false: "false"}[pages == 1] + `}`)
		_, _ = w.Write([]byte(b.String()))
	}))
	defer srv.Close()

	people, err := New(srv.URL, testLogger()).WithKey("k").People(context.Background())
	if err != nil {
		t.Fatalf("people: %v", err)
	}
	if len(people) != 600 || pages != 2 {
		t.Errorf("got %d people in %d pages", len(people), pages)
	}
}

func TestUpdatePersonBody(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/api/people/p1" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		body = nil
		_ = json.Unmarshal(raw, &body)
		_, _ = w.Write([]byte(`{"id":"p1","name":"Ann","birthDate":null,"isHidden":false}`))
	}))
	defer srv.Close()
	c := New(srv.URL, testLogger()).WithKey("k")

	name := "Ann"
	if _, err := c.UpdatePerson(context.Background(), "p1", PersonPatch{Name: &name}); err != nil {
		t.Fatal(err)
	}
	if len(body) != 1 || body["name"] != "Ann" {
		t.Errorf("name patch = %v", body)
	}

	if _, err := c.UpdatePerson(context.Background(), "p1", PersonPatch{ClearBirthDate: true}); err != nil {
		t.Fatal(err)
	}
	if v, ok := body["birthDate"]; !ok || v != nil {
		t.Errorf("clear must send an explicit null, got %v (present %v)", v, ok)
	}
}

func TestMergePeopleOrder(t *testing.T) {
	var body struct {
		IDs []string `json:"ids"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/people/merge" {
			t.Errorf("path %s", r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = w.Write([]byte(`[{"id":"src","success":true}]`))
	}))
	defer srv.Close()

	if err := New(srv.URL, testLogger()).WithKey("k").MergePeople(context.Background(), "dst", "src"); err != nil {
		t.Fatal(err)
	}
	if len(body.IDs) != 2 || body.IDs[0] != "dst" || body.IDs[1] != "src" {
		t.Errorf("target must go first, got %v", body.IDs)
	}
}

func TestMergePeopleRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"src","success":false,"error":"no_permission"}]`))
	}))
	defer srv.Close()

	err := New(srv.URL, testLogger()).WithKey("k").MergePeople(context.Background(), "dst", "src")
	if err == nil || !strings.Contains(err.Error(), "no_permission") {
		t.Errorf("err = %v", err)
	}
}

func TestPersonAssetsFilterAndCursor(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = w.Write([]byte(`{"assets":{"items":[
			{"id":"a1","type":"IMAGE","localDateTime":"2023-05-01T12:00:00.000Z"},
			{"id":"a2","type":"VIDEO"},
			{"id":"a3","type":"IMAGE","isTrashed":true},
			{"id":"a4","type":"IMAGE"}
		],"nextCursor":"next"}}`))
	}))
	defer srv.Close()

	items, next, err := New(srv.URL, testLogger()).WithKey("k").PersonAssets(context.Background(), "p1", "cur", 50)
	if err != nil {
		t.Fatal(err)
	}
	if next != "next" || len(items) != 2 || items[0].ID != "a1" || items[1].ID != "a4" {
		t.Errorf("items = %+v next = %q", items, next)
	}
	if d, ok := items[0].Taken(); !ok || d.Format("02.01.2006") != "01.05.2023" {
		t.Errorf("taken = %v %v", d, ok)
	}
	filter, _ := body["filter"].(map[string]any)
	ids, _ := filter["personIds"].(map[string]any)
	if any, _ := ids["any"].([]any); len(any) != 1 || any[0] != "p1" {
		t.Errorf("filter = %v", body["filter"])
	}
	if body["cursor"] != "cur" || body["size"] != float64(50) {
		t.Errorf("body = %v", body)
	}
	if _, old := body["personIds"]; old {
		t.Error("deprecated personIds must not be sent")
	}
}

func TestFaceOfPicksBiggestOfPerson(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("id") != "asset1" {
			t.Errorf("query %s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`[
			{"id":"f1","boundingBoxX1":0,"boundingBoxY1":0,"boundingBoxX2":10,"boundingBoxY2":10,"imageWidth":100,"imageHeight":100,"person":{"id":"me"}},
			{"id":"f2","boundingBoxX1":0,"boundingBoxY1":0,"boundingBoxX2":50,"boundingBoxY2":50,"imageWidth":100,"imageHeight":100,"person":{"id":"me"}},
			{"id":"f3","boundingBoxX1":0,"boundingBoxY1":0,"boundingBoxX2":90,"boundingBoxY2":90,"imageWidth":100,"imageHeight":100,"person":{"id":"other"}},
			{"id":"f4","boundingBoxX1":0,"boundingBoxY1":0,"boundingBoxX2":99,"boundingBoxY2":99,"imageWidth":100,"imageHeight":100,"person":null}
		]`))
	}))
	defer srv.Close()

	c := New(srv.URL, testLogger()).WithKey("k")
	f, ok, err := c.FaceOf(context.Background(), "asset1", "me")
	if err != nil || !ok || f.ID != "f2" {
		t.Errorf("face = %+v ok=%v err=%v", f, ok, err)
	}
	if _, ok, _ := c.FaceOf(context.Background(), "asset1", "nobody"); ok {
		t.Error("unknown person must not match")
	}
}
