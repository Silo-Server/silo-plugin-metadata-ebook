package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Silo-Server/silo-plugin-ebook-metadata/metadata"
)

type hardcoverGraphQLRequest struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
}

func newHardcoverFake(t *testing.T, apiKey string) (*httptest.Server, *HardcoverClient, *int, *hardcoverGraphQLRequest) {
	t.Helper()
	book := loadProviderFixture(t, "hardcover_book.json")
	search := loadProviderFixture(t, "hardcover_search.json")
	missing := []byte(`{"data":{"books_by_pk":null}}`)
	requests := 0
	var lastReq hardcoverGraphQLRequest

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+apiKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		body, _ := io.ReadAll(r.Body)
		var parsed hardcoverGraphQLRequest
		if err := json.Unmarshal(body, &parsed); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		lastReq = parsed
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(strings.ToLower(parsed.Query), "_ilike") {
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"error":"ilike and related operations are not permitted on this server."}`))
			return
		}
		switch {
		case strings.Contains(parsed.Query, "books_by_pk"):
			if id, ok := parsed.Variables["id"].(float64); ok && id == 97844 {
				w.Write(book)
				return
			}
			w.Write(missing)
		case strings.Contains(parsed.Query, "search(") && strings.Contains(parsed.Query, `query_type: "Book"`):
			w.Write(search)
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	client := NewHardcoverClientAt(srv.URL, apiKey, "test-agent")
	client.client = srv.Client()
	return srv, client, &requests, &lastReq
}

func TestHardcoverNoKeySearchFetchReturnNil(t *testing.T) {
	srv, client, requests, _ := newHardcoverFake(t, "")
	defer srv.Close()

	matches, err := client.Search(context.Background(), metadata.SearchQuery{Title: "Project Hail Mary"})
	if err != nil || matches != nil {
		t.Fatalf("Search() = %#v, %v; want nil, nil", matches, err)
	}
	match, err := client.Fetch(context.Background(), "97844")
	if err != nil || match != nil {
		t.Fatalf("Fetch() = %#v, %v; want nil, nil", match, err)
	}
	if *requests != 0 {
		t.Fatalf("made %d requests without key, want 0", *requests)
	}
}

func TestHardcoverFetchByID(t *testing.T) {
	srv, client, _, _ := newHardcoverFake(t, "test-key")
	defer srv.Close()

	match, err := client.Fetch(context.Background(), "97844")
	if err != nil {
		t.Fatal(err)
	}
	if match == nil {
		t.Fatal("Fetch() returned nil")
	}
	if match.Provider != "hardcover" || match.ProviderID != "97844" {
		t.Fatalf("provider fields = %#v", match)
	}
	if match.Title != "Project Hail Mary" || match.ISBN != "9780593135204" || match.PublishYear != 2021 {
		t.Fatalf("mapped fields = %#v", match)
	}
	if len(match.Authors) != 1 || match.Authors[0] != "Andy Weir" {
		t.Fatalf("Authors = %#v", match.Authors)
	}
	if match.CoverURL != "https://example/cover.jpg" || match.PageCount != 476 {
		t.Fatalf("mapped fields = %#v", match)
	}
}

func TestHardcoverFetchMissing(t *testing.T) {
	srv, client, _, _ := newHardcoverFake(t, "test-key")
	defer srv.Close()

	match, err := client.Fetch(context.Background(), "99999")
	if err != nil {
		t.Fatalf("Fetch() error = %v, want nil", err)
	}
	if match != nil {
		t.Fatalf("Fetch() = %#v, want nil", match)
	}
}

func TestHardcoverSearchByText(t *testing.T) {
	srv, client, _, lastReq := newHardcoverFake(t, "test-key")
	defer srv.Close()

	matches, err := client.Search(context.Background(), metadata.SearchQuery{Title: "Project Hail Mary"})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := lastReq.Variables["q"].(string); got != "Project Hail Mary" {
		t.Fatalf("search variable q = %q, want %q", got, "Project Hail Mary")
	}
	if len(matches) != 1 {
		t.Fatalf("Search() returned %d matches, want 1", len(matches))
	}
	match := matches[0]
	if match.Provider != "hardcover" || match.ProviderID != "97844" {
		t.Fatalf("Search()[0] = %#v", match)
	}
	if match.Title != "Project Hail Mary" || match.Description != "A lone astronaut." || match.PublishYear != 2021 {
		t.Fatalf("mapped fields = %#v", match)
	}
	if len(match.Authors) != 1 || match.Authors[0] != "Andy Weir" {
		t.Fatalf("Authors = %#v", match.Authors)
	}
	if match.CoverURL != "https://example/cover.jpg" || match.PageCount != 476 {
		t.Fatalf("mapped fields = %#v", match)
	}

	fetched, err := client.Fetch(context.Background(), match.ProviderID)
	if err != nil {
		t.Fatalf("Fetch(%q) error = %v", match.ProviderID, err)
	}
	if fetched == nil || fetched.ProviderID != "97844" {
		t.Fatalf("Fetch(%q) = %#v, want book 97844", match.ProviderID, fetched)
	}
}

func TestHardcoverSearchEmptyHits(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":{"search":{"results":{"found":0,"hits":[]}}}}`))
	}))
	defer srv.Close()

	client := NewHardcoverClientAt(srv.URL, "test-key", "test-agent")
	client.client = srv.Client()

	matches, err := client.Search(context.Background(), metadata.SearchQuery{Title: "No Such Book"})
	if err != nil {
		t.Fatalf("Search() error = %v, want nil", err)
	}
	if len(matches) != 0 {
		t.Fatalf("Search() = %#v, want empty", matches)
	}
}

func TestHardcoverSearchNullResultsReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":{"search":{"results":null}}}`))
	}))
	defer srv.Close()

	client := NewHardcoverClientAt(srv.URL, "test-key", "test-agent")
	client.client = srv.Client()

	matches, err := client.Search(context.Background(), metadata.SearchQuery{Title: "Project Hail Mary"})
	if err == nil {
		t.Fatalf("Search() = %#v, nil; want error on null results", matches)
	}
}

func TestHardcoverSearchSkipsUnfetchableIDsAndFallsBackToReleaseYear(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":{"search":{"results":{"found":4,"hits":[
			{"document":{"id":"not-a-number","title":"Bad ID"}},
			{"document":{"id":"0","title":"Zero ID"}},
			{"document":{"id":"2147483648","title":"Overflow ID"}},
			{"document":{"id":"427578","title":"Project Hail Mary","release_year":2021,"contributions":[{"author":null},{"author":{"name":"Andy Weir"}}]}}
		]}}}}`))
	}))
	defer srv.Close()

	client := NewHardcoverClientAt(srv.URL, "test-key", "test-agent")
	client.client = srv.Client()

	matches, err := client.Search(context.Background(), metadata.SearchQuery{Title: "Project Hail Mary"})
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(matches) != 1 {
		t.Fatalf("Search() returned %d matches, want 1: %#v", len(matches), matches)
	}
	if matches[0].ProviderID != "427578" || matches[0].PublishYear != 2021 {
		t.Fatalf("Search()[0] = %#v, want id 427578 and year 2021", matches[0])
	}
	if len(matches[0].Authors) != 1 || matches[0].Authors[0] != "Andy Weir" {
		t.Fatalf("Authors = %#v, want [Andy Weir]", matches[0].Authors)
	}
}

func TestHardcoverFetchInvalidIDsReturnNil(t *testing.T) {
	srv, client, requests, _ := newHardcoverFake(t, "test-key")
	defer srv.Close()

	for _, id := range []string{"not-a-number", "0", "2147483648"} {
		match, err := client.Fetch(context.Background(), id)
		if err != nil {
			t.Fatalf("Fetch(%q) error = %v, want nil", id, err)
		}
		if match != nil {
			t.Fatalf("Fetch(%q) = %#v, want nil", id, match)
		}
	}
	if *requests != 0 {
		t.Fatalf("made %d requests for invalid IDs, want 0", *requests)
	}
}
