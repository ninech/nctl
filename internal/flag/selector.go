package flag

import (
	"strings"

	"k8s.io/apimachinery/pkg/labels"
)

// Selector filters listed resources, as kubectl's -l does.
type Selector struct{ labels.Selector }

// UnmarshalText parses a label selector, e.g. "key1=value1,key2 in (a,b)".
func (s *Selector) UnmarshalText(text []byte) error {
	sel, err := labels.Parse(strings.TrimSpace(string(text)))
	if err != nil {
		return err
	}
	s.Selector = sel
	return nil
}
