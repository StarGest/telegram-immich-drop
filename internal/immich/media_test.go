package immich

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

const testAsset = "0b6f3c5e-1a2d-4c8e-9f10-aabbccddeeff"

func TestOpenAsset(t *testing.T) {
	want := map[Variant]string{
		VariantThumb:    "/api/assets/" + testAsset + "/thumbnail?size=thumbnail",
		VariantPreview:  "/api/assets/" + testAsset + "/thumbnail?size=preview",
		VariantVideo:    "/api/assets/" + testAsset + "/video/playback",
		VariantOriginal: "/api/assets/" + testAsset + "/original",
	}

	var gotURI, gotKey, gotRange, gotCookie string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURI, gotKey = r.URL.RequestURI(), r.Header.Get("x-api-key")
		gotRange, gotCookie = r.Header.Get("Range"), r.Header.Get("Cookie")
		w.WriteHeader(http.StatusPartialContent)
	}))
	defer srv.Close()

	c := New(srv.URL, testLogger()).WithKey("secret")
	in := http.Header{"Range": {"bytes=0-9"}, "Cookie": {"a=b"}}
	for v, path := range want {
		resp, err := c.OpenAsset(context.Background(), testAsset, v, in)
		if err != nil {
			t.Fatalf("variant %d: %v", v, err)
		}
		_ = resp.Body.Close()
		if gotURI != path || gotKey != "secret" || gotRange != "bytes=0-9" || gotCookie != "" {
			t.Errorf("variant %d: uri %q key %q range %q cookie %q", v, gotURI, gotKey, gotRange, gotCookie)
		}
	}
}

func TestOpenAssetRejects(t *testing.T) {
	c := New("http://127.0.0.1:1", testLogger()).WithKey("k")
	for _, id := range []string{"", "../../api/users", testAsset + "/../x"} {
		if _, err := c.OpenAsset(context.Background(), id, VariantOriginal, http.Header{}); err == nil {
			t.Errorf("%q must fail", id)
		}
	}
	if _, err := c.OpenAsset(context.Background(), testAsset, Variant(9), http.Header{}); err == nil {
		t.Error("unknown variant must fail")
	}
}
