package flag

import (
	"maps"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/labels"
)

func TestLabels(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		args    []string
		current map[string]string
		want    map[string]string
		wantErr bool
	}{
		"none": {
			current: map[string]string{"a": "1"},
			want:    map[string]string{"a": "1"},
		},
		"set": {
			args: []string{"a=1", "example.com/b=2"},
			want: map[string]string{"a": "1", "example.com/b": "2"},
		},
		"empty value": {
			args: []string{"a="},
			want: map[string]string{"a": ""},
		},
		"overwrite and keep others": {
			args:    []string{"a=3"},
			current: map[string]string{"a": "1", "b": "2"},
			want:    map[string]string{"a": "3", "b": "2"},
		},
		"remove": {
			args:    []string{"a-"},
			current: map[string]string{"a": "1", "b": "2"},
			want:    map[string]string{"b": "2"},
		},
		"value with dash is set, not removed": {
			args: []string{"a=b-c"},
			want: map[string]string{"a": "b-c"},
		},
		// "a=b-" is not a removal of "a=b" but an invalid value.
		"value ending in dash": {args: []string{"a=b-"}, wantErr: true},
		"last occurrence wins": {
			args: []string{"a=1", "a=2"},
			want: map[string]string{"a": "2"},
		},
		"missing value":      {args: []string{"a"}, wantErr: true},
		"invalid key":        {args: []string{"in valid=1"}, wantErr: true},
		"invalid value":      {args: []string{"a=in valid"}, wantErr: true},
		"invalid remove key": {args: []string{"in valid-"}, wantErr: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			is := require.New(t)

			var l Labels
			var err error
			for _, arg := range tc.args {
				if err = l.UnmarshalText([]byte(arg)); err != nil {
					break
				}
			}
			if tc.wantErr {
				is.Error(err)
				return
			}
			is.NoError(err)

			before := maps.Clone(tc.current)
			is.Equal(tc.want, l.Apply(tc.current))
			is.Equal(before, tc.current, "current must not be modified")
		})
	}
}

func TestSelector(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		arg     string
		matches map[string]string
		wantErr bool
	}{
		"equality":  {arg: "a=1", matches: map[string]string{"a": "1"}},
		"set based": {arg: " a in (1,2),!b ", matches: map[string]string{"a": "2"}},
		"invalid":   {arg: "a===", wantErr: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			is := require.New(t)

			var s Selector
			err := s.UnmarshalText([]byte(tc.arg))
			if tc.wantErr {
				is.Error(err)
				return
			}
			is.NoError(err)
			is.True(s.Matches(labels.Set(tc.matches)))
		})
	}
}

func TestSelectorZeroValue(t *testing.T) {
	t.Parallel()
	is := require.New(t)

	var s Selector
	is.True(s.Empty())
	is.Equal("", s.String())
	is.True(s.Matches(labels.Set{"a": "1"}))
}

func TestNewLabels(t *testing.T) {
	t.Parallel()
	is := require.New(t)

	var l NewLabels
	is.NoError(l.UnmarshalText([]byte("a=1")))
	is.Error(l.UnmarshalText([]byte("b-")))
	is.Error(l.UnmarshalText([]byte("in valid=1")))
	is.Equal(map[string]string{"a": "1"}, l.Apply(nil))
}
