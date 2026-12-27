package logs_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/logs"
)

func TestCleanText(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ in, want string }{
		"plain":            {"GET /health 200\tok\nnext", "GET /health 200\tok\nnext"},
		"accents":          {"conexión añadida ✓ 日本", "conexión añadida ✓ 日本"},
		"colors":           {"\x1b[31;1merror\x1b[0m: boom", "error: boom"},
		"osc title":        {"a\x1b]0;hidden title\x07b", "ab"},
		"osc link":         {"\x1b]8;;http://evil\x1b\\click\x1b]8;;\x1b\\", "click"},
		"unterminated osc": {"a\x1b]0;still visible", "a0;still visible"},
		"charset":          {"a\x1b(Bb", "ab"},
		"c1 csi":           {"a\u009b31mb", "ab"},
		"nested escape":    {"\x1b\x1b[0m[0mx", "[0mx"},
		"lone escape":      {"x\x1b", "x"},
		"controls":         {"a\x00b\x08c\rd\x7fe", "abcde"},
		"zero width":       {"pa\u200bss\u2060wo\ufeffrd", "password"},
		"bidi":             {"\u202eevil\u202c \u2066x\u2069", "evil x"},
		"tags":             {"hi\U000E0049\U000E0067\U000E006E", "hi"},
		"variation":        {"a\ufe0f\U000E0101b", "ab"},
		"fillers":          {"a\u3164\u115f\u2800b", "ab"},
		"line separators":  {"a\u2028b\u2029c", "abc"},
		"invalid utf8":     {"a\xffb", "a\ufffdb"},
	}
	for name, tc := range cases {
		if got := logs.CleanText(tc.in); got != tc.want {
			t.Errorf("%s: CleanText(%q) = %q, want %q", name, tc.in, got, tc.want)
		}
	}
}

func TestRedactPatterns(t *testing.T) {
	t.Parallel()
	const leak = "S3cretValue99"
	hidden := []string{
		"Authorization: Bearer " + leak,
		"authorization: bearer  " + leak,
		"key sk-" + leak + leak,
		"KEY_sk-proj-" + leak,
		"git ghp_" + leak + leak,
		"id AKIAS3CRETVALUE99XYZ",
		"dial postgres://admin:" + leak + "@db:5432/app",
		"dial postgres://admin:ab/" + leak + "@db:5432/app",
		"redis://:" + leak + "@cache:6379",
		"password=" + leak,
		"DB_PASSWORD = " + leak,
		`password="two words ` + leak + `"`,
		`{\"password\":\"` + leak + `\"}`,
		`{"password": "` + leak + `", "user": "bob"}`,
		"/callback?access_token=" + leak + "&state=1",
		"token='" + leak + "'",
		"agent orbx_agt_abcd1234_" + leak + "_" + leak,
	}
	for _, in := range hidden {
		got := logs.RedactPatterns(in)
		if strings.Contains(strings.ToLower(got), strings.ToLower(leak)) || !strings.Contains(got, "[REDACTED]") {
			t.Errorf("RedactPatterns(%q) = %q", in, got)
		}
		if again := logs.RedactPatterns(got); strings.Contains(again, leak) {
			t.Errorf("second pass leaked: %q", again)
		}
	}
	for _, in := range []string{
		"risk-management-dashboard ready",
		"GET http://localhost:8080/users/a@b.com 200",
		"unexpected token: } in JSON at position 4",
		"password reset requested",
		"tokens used: 512",
	} {
		if got := logs.RedactPatterns(in); got != in {
			t.Errorf("RedactPatterns(%q) = %q, want it unchanged", in, got)
		}
	}
	if got := logs.RedactPatterns("/cb?token=" + leak + "&state=1"); got != "/cb?token=[REDACTED]&state=1" {
		t.Errorf("neighbouring data lost: %q", got)
	}
}

// Hidden characters must not split a secret, whether known by value or by shape.
func TestAgentTextCleansBeforeRedacting(t *testing.T) {
	t.Parallel()
	mgr := logs.NewManager(t.TempDir(), 0, 0)
	mgr.RegisterSecrets("app-1", []string{"registered-value"})
	in := "pass\u200bword=hun\x1b[0mter2 regis\u2060tered-\x1b[1mvalue gh\u200dp_abcdefghijkl"
	got := mgr.AgentText("app-1", in)
	if want := "password=[REDACTED] [REDACTED] [REDACTED]"; got != want {
		t.Fatalf("AgentText = %q, want %q", got, want)
	}
}

func TestTruncateAgentMessage(t *testing.T) {
	t.Parallel()
	exact := strings.Repeat("a", logs.MaxAgentMessageBytes)
	if got := logs.TruncateAgentMessage(exact); got != exact {
		t.Fatal("a message at the limit must not change")
	}
	for pad := range 4 {
		got := logs.TruncateAgentMessage(strings.Repeat("a", pad) + strings.Repeat("€", 3000))
		if len(got) > logs.MaxAgentMessageBytes || !utf8.ValidString(got) || !strings.HasSuffix(got, "…[truncated]") {
			t.Fatalf("pad %d: len=%d valid=%v suffix=%q", pad, len(got), utf8.ValidString(got), got[len(got)-20:])
		}
	}
}
