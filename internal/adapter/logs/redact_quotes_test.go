package logs_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/orbix-deploy/orbix-deploy/internal/adapter/logs"
)

func TestRedactPatternsMixedQuotes(t *testing.T) {
	for _, secret := range []string{`abc'defghijkl`, `abc"defghijkl`, `abc\defghijkl`, `abc'"\defghijkl`} {
		object, _ := json.Marshal(map[string]string{"password": secret, "diagnostic": "keep-this-field"})
		inputs := []string{string(object), fmt.Sprintf("password=%s", secret)}
		if !strings.Contains(secret, `"`) && !strings.Contains(secret, `\`) {
			inputs = append(inputs, "postgres://admin:"+secret+"@db:5432/app")
		}
		for _, input := range inputs {
			got := logs.RedactPatterns(input)
			if strings.Contains(got, "defghijkl") {
				t.Errorf("suffix survives: %q => %q", input, got)
			}
		}
		got := logs.RedactPatterns(string(object))
		if !strings.Contains(got, "keep-this-field") {
			t.Errorf("ordinary sibling removed: %q => %q", object, got)
		}
	}
	for _, input := range []string{"GET http://localhost:8080/users/a'b@c.com 200", "password reset requested", "unexpected token: }"} {
		if got := logs.RedactPatterns(input); got != input {
			t.Errorf("ordinary prose changed: %q => %q", input, got)
		}
	}
}
