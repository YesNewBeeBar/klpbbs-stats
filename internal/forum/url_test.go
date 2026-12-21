package forum

import "testing"

func TestParseThreadURL(t *testing.T) {
	cases := []struct {
		raw     string
		want    int64
		wantErr bool
	}{
		{"https://klpbbs.com/thread-12345-1-1.html", 12345, false},
		{"https://www.klpbbs.com/thread-67890-2-1.html?extra=1#postlist", 67890, false},
		{"https://klpbbs.com/forum.php?mod=viewthread&tid=12345&mobile=2", 12345, false},
		{"http://klpbbs.com/forum.php?tid=42", 42, false},
		{"https://example.com/thread-12345-1-1.html", 0, true},
		{"https://klpbbs.com.evil.example/thread-12345-1-1.html", 0, true},
		{"https://klpbbs.com/space-uid-254543.html", 0, true},
		{"javascript:alert(1)", 0, true},
		{"https://klpbbs.com/thread-0-1-1.html", 0, true},
		{"", 0, true},
	}
	for _, tc := range cases {
		got, err := ParseThreadURL(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseThreadURL(%q) expected error, got %d", tc.raw, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseThreadURL(%q) unexpected error: %v", tc.raw, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseThreadURL(%q) = %d, want %d", tc.raw, got, tc.want)
		}
	}
}

func TestCanonicalAndFetchURL(t *testing.T) {
	if got := CanonicalThreadURL(12345); got != "https://klpbbs.com/thread-12345-1-1.html" {
		t.Fatalf("CanonicalThreadURL = %q", got)
	}
	if got := FetchURL("https://klpbbs.com/", 12345); got != "https://klpbbs.com/forum.php?mod=viewthread&tid=12345&mobile=2" {
		t.Fatalf("FetchURL = %q", got)
	}
}
