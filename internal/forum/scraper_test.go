package forum

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestScraperPrefersMobileAndFallsBack(t *testing.T) {
	mobileStatus := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("tid") != "123" || r.URL.Query().Get("mobile") != "2" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if strings.Contains(r.UserAgent(), "iPhone") {
			if mobileStatus != http.StatusOK {
				http.Error(w, "blocked", mobileStatus)
				return
			}
			_, _ = w.Write([]byte(wapFixture))
			return
		}
		_, _ = w.Write([]byte(pcFixture))
	}))
	defer server.Close()

	scraper := NewScraper(server.URL, server.Client())
	parsed, err := scraper.Fetch(context.Background(), 123)
	if err != nil {
		t.Fatalf("Fetch mobile: %v", err)
	}
	if parsed.Source != "mobile" || parsed.Title != "WAP 测试帖" {
		t.Fatalf("unexpected mobile result: %+v", parsed)
	}

	mobileStatus = http.StatusServiceUnavailable
	parsed, err = scraper.Fetch(context.Background(), 123)
	if err != nil {
		t.Fatalf("Fetch fallback: %v", err)
	}
	if parsed.Source != "desktop" || parsed.Title != "测试帖子" {
		t.Fatalf("unexpected fallback result: %+v", parsed)
	}
}

func TestScraperReportsBothFailures(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "forbidden", http.StatusForbidden)
	}))
	defer server.Close()
	scraper := NewScraper(server.URL, server.Client())
	_, err := scraper.Fetch(context.Background(), 123)
	if err == nil {
		t.Fatalf("expected error")
	}
	if !strings.Contains(err.Error(), "HTTP 403") {
		t.Fatalf("error should mention status: %v", err)
	}
}
