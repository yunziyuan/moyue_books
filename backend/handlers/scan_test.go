package handlers

import (
	"strings"
	"testing"
)

func TestFirstDirCategory(t *testing.T) {
	cases := []struct {
		rel     string
		baseDir string
		want    string
	}{
		{"小说/三体.epub", "/Users/me/Books", "小说"},
		{"小说/科幻/三体.epub", "/Users/me/Books", "小说"},
		{"./技术资料/go.pdf", "/Users/me/Books", "技术资料"},
		{"三体.epub", "/Users/me/Books", "Books"},
		{"", "/Users/me/Books", "Books"},
		{"三体.epub", "/", ""},
		{strings.Repeat("长", 140) + "/a.epub", "/Users/me/Books", strings.Repeat("长", 128)},
	}
	for _, tc := range cases {
		got := firstDirCategory(tc.rel, tc.baseDir)
		if got != tc.want {
			t.Errorf("firstDirCategory(%q, %q) = %q, want %q", tc.rel, tc.baseDir, got, tc.want)
		}
	}
}
