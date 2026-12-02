package flag

import (
	"fmt"
	"maps"
	"strings"

	"k8s.io/apimachinery/pkg/api/validate/content"
)

// Labels collects repeatable "KEY=VALUE" (set) and "KEY-" (remove) flag
// values, like kubectl label. kong calls UnmarshalText once per occurrence
// on the same value, so occurrences accumulate.
//
//	--label review=true --label pr=42 --label old-
type Labels struct {
	set    map[string]string
	remove []string
}

// UnmarshalText parses a single "KEY=VALUE" or "KEY-" flag occurrence.
func (l *Labels) UnmarshalText(text []byte) error {
	s := strings.TrimSpace(string(text))
	if key, ok := cutRemoval(s); ok {
		if errs := content.IsLabelKey(key); len(errs) > 0 {
			return fmt.Errorf("invalid label key %q: %s", key, strings.Join(errs, "; "))
		}
		l.remove = append(l.remove, key)
		return nil
	}
	key, value, ok := strings.Cut(s, "=")
	if !ok {
		return fmt.Errorf("invalid label %q: expected KEY=VALUE or KEY-", s)
	}
	if errs := content.IsLabelKey(key); len(errs) > 0 {
		return fmt.Errorf("invalid label key %q: %s", key, strings.Join(errs, "; "))
	}
	if errs := content.IsLabelValue(value); len(errs) > 0 {
		return fmt.Errorf("invalid label value %q: %s", value, strings.Join(errs, "; "))
	}
	if l.set == nil {
		l.set = map[string]string{}
	}
	l.set[key] = value
	return nil
}

// Apply returns current with the requested changes. current is not modified.
func (l Labels) Apply(current map[string]string) map[string]string {
	if len(l.set) == 0 && len(l.remove) == 0 {
		return current
	}
	out := maps.Clone(current)
	if out == nil {
		out = map[string]string{}
	}
	maps.Copy(out, l.set)
	for _, k := range l.remove {
		delete(out, k)
	}
	return out
}

// NewLabels is [Labels] for a resource being created: as it has no labels
// yet, "KEY-" is rejected instead of being silently ignored.
type NewLabels struct {
	Labels
}

// UnmarshalText parses a single "KEY=VALUE" flag occurrence.
func (l *NewLabels) UnmarshalText(text []byte) error {
	if key, ok := cutRemoval(strings.TrimSpace(string(text))); ok {
		return fmt.Errorf("cannot remove label %q from a new resource, expected KEY=VALUE", key)
	}
	return l.Labels.UnmarshalText(text)
}

// cutRemoval returns the key of a "KEY-" removal and whether s is one.
// "a=b-" is not a removal but a (invalid) value.
func cutRemoval(s string) (string, bool) {
	if strings.Contains(s, "=") {
		return "", false
	}
	return strings.CutSuffix(s, "-")
}
