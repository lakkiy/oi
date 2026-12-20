package provider

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

type ModelSpec struct {
	Provider string
	Model    string
	Effort   string
}

func Efforts() []string { return []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"} }

func (s ModelSpec) String() string {
	name := s.Provider + "/" + s.Model
	if s.Effort != "" {
		name += ":" + s.Effort
	}
	return name
}

// ParseModel splits only the first slash. Gateways often namespace models,
// and tags like ":8b" and ":free" belong to the model name.
func ParseModel(value string) (ModelSpec, error) {
	p, m, ok := strings.Cut(value, "/")
	if !ok || p == "" || strings.IndexFunc(value, unicode.IsControl) >= 0 || strings.IndexFunc(value, unicode.IsSpace) >= 0 || strings.Contains(p, ":") {
		return ModelSpec{}, fmt.Errorf("expected provider/model[:effort], got %q", value)
	}
	var effort string
	if i := strings.LastIndexByte(m, ':'); i >= 0 {
		if slices.Contains(Efforts(), m[i+1:]) {
			m, effort = m[:i], m[i+1:]
		}
	}
	if m == "" || strings.HasPrefix(m, "/") || strings.HasSuffix(m, ":") || strings.HasSuffix(m, "/") {
		return ModelSpec{}, fmt.Errorf("expected a model name in %q", value)
	}
	return ModelSpec{p, m, effort}, nil
}
