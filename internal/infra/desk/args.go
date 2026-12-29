package desk

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/capikit/capibox/internal/domain"
)

// ArgString reads a text argument.
func ArgString(args map[string]any, k string) string {
	switch v := args[k].(type) {
	case string:
		return v
	case nil:
		return ""
	case json.Number:
		return v.String()
	}
	return fmt.Sprint(args[k])
}

// ArgInt reads a number argument.
func ArgInt(args map[string]any, k string) int {
	switch v := args[k].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	case string:
		var n int
		_, _ = fmt.Sscan(v, &n)
		return n
	}
	return 0
}

// ArgVars reads variables: a map of names to what they hold.
func ArgVars(args map[string]any, k string) (map[string]string, error) {
	in, ok := args[k].(map[string]any)
	if !ok && args[k] != nil {
		return nil, domain.Invalid(k, "variables are written NAME: value")
	}
	out := make(map[string]string, len(in))
	for name, v := range in {
		switch v.(type) {
		case map[string]any, []any:
			return nil, domain.Invalid(k, name+": a value written here, not a key of a secret or config")
		}
		if name == "" || strings.ContainsAny(name, "= \t\n\x00") {
			return nil, domain.Invalid(k, fmt.Sprintf("%q is not the name of a variable", name))
		}
		out[name] = ArgString(in, name)
	}
	return out, nil
}

// ArgBool reads a true/false argument.
func ArgBool(args map[string]any, k string) bool {
	switch v := args[k].(type) {
	case bool:
		return v
	case string:
		return v == "true" || v == "1" || v == "yes"
	}
	return false
}
