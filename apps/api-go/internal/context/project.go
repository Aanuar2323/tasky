package context

import (
	"path"
	"regexp"
	"strings"
)

type Rule struct {
	Name, Desc string
	Tags       []string
	Enabled    bool
}

var heading = regexp.MustCompile(`^###\s+(.+)`)
var desc = regexp.MustCompile(`^-\s+(.+)`)
var tag = regexp.MustCompile("^`([^`]+)`$")

func ParseRules(markdown string) []Rule {
	out := []Rule{}
	var cur *Rule
	for _, line := range strings.Split(markdown, "\n") {
		if m := heading.FindStringSubmatch(line); m != nil {
			if cur != nil {
				out = append(out, *cur)
			}
			cur = &Rule{Name: strings.TrimSpace(m[1]), Enabled: true}
			continue
		}
		if cur == nil {
			continue
		}
		if m := desc.FindStringSubmatch(line); m != nil {
			cur.Desc = strings.TrimSpace(m[1])
		} else if m := tag.FindStringSubmatch(line); m != nil {
			t := strings.TrimSpace(m[1])
			if t == "disabled" {
				cur.Enabled = false
			} else if t != "enabled" {
				cur.Tags = append(cur.Tags, t)
			}
		}
	}
	if cur != nil {
		out = append(out, *cur)
	}
	return out
}

// defaults must be supplied from database-configured template definitions.
func RenderActiveRules(markdown string, defaults []string) string {
	s := strings.TrimSpace(markdown)
	if s == "" {
		return ""
	}
	rules := ParseRules(s)
	if len(rules) > 0 {
		lines := []string{}
		for _, r := range rules {
			if r.Enabled {
				if r.Desc != "" && r.Desc != "Sin descripcion" {
					lines = append(lines, "- "+r.Name+": "+r.Desc)
				} else {
					lines = append(lines, "- "+r.Name)
				}
			}
		}
		return strings.Join(lines, "\n")
	}
	return CleanSummary(s, defaults)
}
func CleanSummary(s string, defaults []string) string {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "**Instrucciones:**") {
		return ""
	}
	norm := func(x string) string { return strings.Join(strings.Fields(x), " ") }
	for _, d := range defaults {
		if norm(s) == norm(d) {
			return ""
		}
	}
	return s
}
func IsPreviewablePath(rel string) bool {
	p := strings.ReplaceAll(rel, "\\", "/")
	p = strings.TrimPrefix(p, "./")
	p = strings.TrimLeft(p, "/")
	p = path.Clean(p)
	if p == "." || strings.HasPrefix(p, "..") || path.IsAbs(p) {
		return false
	}
	for _, segment := range strings.Split(p, "/") {
		if strings.HasPrefix(segment, ".") {
			return false
		}
	}
	base := path.Base(p)
	if base == "rules(ajkwygebfickuvaulwakfjbscfa).md" || base == "summary(ajkwygebfickuvaulwakfjbscfa).md" {
		return false
	}
	return strings.HasPrefix(p, "files/") || strings.HasPrefix(p, "ai/layer2/areas/") || strings.HasPrefix(p, "history/areas/")
}
