package provider

import (
	"fmt"
	"strings"
)

type ModelSpec struct {
	Provider string
	Model    string
	Effort   string
}

// ParseModel splits only the first slash. Gateways often namespace models,
// and tags like ":8b" and ":free" belong to the model name.
func ParseModel(value string) (ModelSpec, error) {
	p, m, ok := strings.Cut(value, "/")
	if !ok || p == "" || strings.ContainsAny(value, " \t\r\n") || strings.Contains(p, ":") {
		return ModelSpec{}, fmt.Errorf("expected provider/model[:effort], got %q", value)
	}
	var effort string
	if i := strings.LastIndexByte(m, ':'); i >= 0 {
		switch m[i+1:] {
		case "none", "minimal", "low", "medium", "high", "xhigh", "max":
			m, effort = m[:i], m[i+1:]
		}
	}
	if m == "" || strings.HasPrefix(m, "/") || strings.HasSuffix(m, ":") || strings.HasSuffix(m, "/") {
		return ModelSpec{}, fmt.Errorf("expected a model name in %q", value)
	}
	return ModelSpec{p, m, effort}, nil
}
