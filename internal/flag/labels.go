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
	if key, ok := strings.CutSuffix(s, "-"); ok && !strings.Contains(s, "=") {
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
