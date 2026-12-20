// Package skill discovers local, explicitly invoked prompt instructions.
package skill

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type Skill struct {
	Name, Description string
	root, dir         string
}

func (s Skill) Command() string { return "/skill:" + s.Name }

var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

func Discover(home, workspace string) []Skill {
	var all []Skill
	seen := map[string]bool{}
	for _, root := range []string{filepath.Join(workspace, ".agents", "skills"), filepath.Join(workspace, ".oi", "skills"), filepath.Join(home, "skills")} {
		dirs, _ := os.ReadDir(root)
		for _, dir := range dirs {
			if !dir.IsDir() {
				continue
			}
			s := Skill{root: root, dir: dir.Name()}
			if _, err := s.read(); err == nil && !seen[s.Name] {
				all = append(all, s)
				seen[s.Name] = true
			}
		}
	}
	slices.SortFunc(all, func(a, b Skill) int { return strings.Compare(a.Name, b.Name) })
	return all
}

func (s *Skill) read() (string, error) {
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return "", err
	}
	defer root.Close()
	path := filepath.Join(s.dir, "SKILL.md")
	info, err := root.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("missing skill file")
	}
	f, err := root.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	const limit = 128 << 10
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		return "", errors.New("cannot read skill (128 KiB limit)")
	}
	body := strings.ReplaceAll(string(data), "\r\n", "\n")
	header, ok := strings.CutPrefix(body, "---\n")
	if ok {
		fields, rest, found := strings.Cut(header, "\n---")
		if !found {
			return "", errors.New("invalid skill header")
		}
		body = rest
		for line := range strings.SplitSeq(fields, "\n") {
			k, v, _ := strings.Cut(line, ":")
			v = strings.Trim(strings.TrimSpace(v), "\"'")
			switch k {
			case "name":
				s.Name = v
			case "description":
				s.Description = v
			}
		}
	}
	if s.Name == "" {
		s.Name = s.dir
	}
	if !validName.MatchString(s.Name) || strings.TrimSpace(body) == "" {
		return "", errors.New("invalid skill")
	}
	return strings.TrimSpace(body), nil
}

func (s Skill) Expand(request string) (string, error) {
	body, err := s.read()
	if err != nil {
		return "", err
	}
	return request + "\n\nInstructions from the selected skill (" + s.Name + "):\n" + body, nil
}
