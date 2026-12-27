package core

import (
	"reflect"
	"testing"
)

func TestNormalizeWatchPaths(t *testing.T) {
	got, err := NormalizeWatchPaths([]string{
		" ./Recolecta-Server/ ",
		"/pnpm-lock.yaml",
		"Recolecta-Web\\src\\**",
		"",
		"Recolecta-Server/**", // duplicate after normalization
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"Recolecta-Server/**", "pnpm-lock.yaml", "Recolecta-Web/src/**"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	if got, err := NormalizeWatchPaths(nil); err != nil || len(got) != 0 {
		t.Fatalf("nil input: got %v, %v", got, err)
	}
}

func TestNormalizeWatchPathsRejectsInvalid(t *testing.T) {
	cases := []string{
		"../secrets/**",
		"api/../../etc",
		"src/**/test.go",
		"api/[",
	}
	for _, p := range cases {
		if _, err := NormalizeWatchPaths([]string{p}); err == nil {
			t.Errorf("pattern %q: expected validation error", p)
		}
	}

	many := make([]string, maxWatchPaths+1)
	for i := range many {
		many[i] = "dir" + string(rune('a'+i%26)) + string(rune('a'+i/26)) + "/**"
	}
	if _, err := NormalizeWatchPaths(many); err == nil {
		t.Error("expected error for too many patterns")
	}
}

func TestMatchesWatchPaths(t *testing.T) {
	patterns := []string{"Recolecta-Server/**", "pnpm-lock.yaml", "packages/*/package.json"}
	cases := []struct {
		name  string
		files []string
		want  bool
	}{
		{"server file", []string{"Recolecta-Server/controllers/user.js"}, true},
		{"web only", []string{"Recolecta-Web/src/App.tsx", "README.md"}, false},
		{"root lockfile", []string{"pnpm-lock.yaml"}, true},
		{"nested lockfile is not root", []string{"Recolecta-Web/pnpm-lock.yaml"}, false},
		{"single-segment glob", []string{"packages/ui/package.json"}, true},
		{"glob does not cross slash", []string{"packages/ui/sub/package.json"}, false},
		{"dir itself is not a file under it", []string{"Recolecta-Server"}, false},
		{"similar prefix is not the dir", []string{"Recolecta-Server-old/x.js"}, false},
		{"no files", nil, false},
	}
	for _, tc := range cases {
		if got := MatchesWatchPaths(patterns, tc.files); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}

	if !MatchesWatchPaths(nil, []string{"anything"}) {
		t.Error("empty pattern list must match everything")
	}
	if !MatchesWatchPaths([]string{"apps/*/**"}, []string{"apps/web/src/main.ts"}) {
		t.Error("glob inside directory prefix should match")
	}
}
