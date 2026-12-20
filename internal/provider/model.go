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
	// Preserve an explicit request for provider defaults across resumes.
	effort := s.Effort
	if effort == "" {
		effort = "default"
	}
	return s.Provider + "/" + s.Model + ":" + effort
}

// ParseModel splits only the first slash. Gateways often namespace models,
// and tags like ":8b" and ":free" belong to the model name.
func ParseModel(value string) (ModelSpec, error) {
	p, m, ok := strings.Cut(value, "/")
	if !ok || p == "" || strings.IndexFunc(value, unicode.IsControl) >= 0 || strings.IndexFunc(value, unicode.IsSpace) >= 0 || strings.Contains(p, ":") {
		return ModelSpec{}, fmt.Errorf("expected provider/model[:effort], got %q", value)
	}
	effort := "high"
	if i := strings.LastIndexByte(m, ':'); i >= 0 {
		suffix := m[i+1:]
		switch {
		case suffix == "default":
			m, effort = m[:i], ""
		case slices.Contains(Efforts(), suffix):
			m, effort = m[:i], suffix
		}
	}
	if m == "" || strings.HasPrefix(m, "/") || strings.HasSuffix(m, ":") || strings.HasSuffix(m, "/") {
		return ModelSpec{}, fmt.Errorf("expected a model name in %q", value)
	}
	return ModelSpec{p, m, effort}, nil
}
