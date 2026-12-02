package flag

import (
	"strings"

	"k8s.io/apimachinery/pkg/labels"
)

// Selector filters listed resources, as kubectl's -l does.
type Selector struct{ labels.Selector }

// Empty returns true if the selector matches everything, which is also the
// case if no selector was given.
func (s Selector) Empty() bool {
	return s.Selector == nil || s.Selector.Empty()
}

// Matches returns true if the labels match the selector. Without a selector
// all labels match.
func (s Selector) Matches(l labels.Labels) bool {
	return s.Selector == nil || s.Selector.Matches(l)
}

// String returns the selector in its string form, "" if no selector was given.
func (s Selector) String() string {
	if s.Selector == nil {
		return ""
	}
	return s.Selector.String()
}

// UnmarshalText parses a label selector, e.g. "key1=value1,key2 in (a,b)".
func (s *Selector) UnmarshalText(text []byte) error {
	sel, err := labels.Parse(strings.TrimSpace(string(text)))
	if err != nil {
		return err
	}
	s.Selector = sel
	return nil
}
